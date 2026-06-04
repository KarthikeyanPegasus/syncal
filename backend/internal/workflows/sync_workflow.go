package workflows

import (
	"time"

	"go.uber.org/cadence/workflow"
	"go.uber.org/zap"

	"github.com/spidey/syncal/internal/queue"
)


// isCalendarNotFound returns true when the activity error is a non-retryable
// CalendarNotFoundError — meaning the calendar row was deleted from the DB
// while this workflow was still running (orphaned workflow after a DB reset).
func isCalendarNotFound(err error) bool {
	return err != nil && err.Error() == ErrCalendarNotFound
}

// OutboundSyncWorkflow durably executes one outbound calendar event operation
// (create / update / delete) via ProcessOutboundEventActivity.
//
// Cadence owns retries and backoff — no goroutines or Redis slots needed.
// WorkflowID = "outbound-{jobID}" with AllowDuplicateFailedOnly gives
// Kafka-replay idempotency without a Redis job:done key.
func OutboundSyncWorkflow(ctx workflow.Context, msg queue.OutboundEventMessage) error {
	ao := workflow.ActivityOptions{
		TaskList:               "syncal-task-list",
		ScheduleToStartTimeout: 10 * time.Minute,
		StartToCloseTimeout:    5 * time.Minute,
		HeartbeatTimeout:       1 * time.Minute,
		RetryPolicy: &workflow.RetryPolicy{
			InitialInterval:    2 * time.Second,
			BackoffCoefficient: 2.0,
			MaximumInterval:    32 * time.Second,
			MaximumAttempts:    maxOutboundRetries,
		},
	}
	return workflow.ExecuteActivity(
		workflow.WithActivityOptions(ctx, ao),
		"ProcessOutboundEventActivity",
		msg,
	).Get(ctx, nil)
}

// SyncSignalName is the Cadence signal channel name for webhook updates.
const SyncSignalName = "webhook-sync-signal"

// WatchRevokedSignalName is the Cadence signal sent when a watch subscription was
// revoked unexpectedly (detected by the renewal workflow). The sync workflow reacts
// by calling HandleWatchRevocationActivity and then doing a full resync.
const WatchRevokedSignalName = "watch-revoked-signal"

// CalendarSyncWorkflow statefully monitors a calendar, syncing on webhook signal or safety timeouts.
func CalendarSyncWorkflow(ctx workflow.Context, calendarID string) error {
	ao := workflow.ActivityOptions{
		TaskList:               "syncal-task-list",
		ScheduleToStartTimeout: 10 * time.Minute,
		StartToCloseTimeout:    5 * time.Minute,
		HeartbeatTimeout:       2 * time.Minute,
		RetryPolicy: &workflow.RetryPolicy{
			InitialInterval:        1 * time.Second,
			BackoffCoefficient:     2.0,
			MaximumInterval:        30 * time.Second,
			MaximumAttempts:        5,
			NonRetriableErrorReasons: []string{ErrCalendarNotFound, "GoogleAuthError", "OutlookAuthError"},
		},
	}
	ctx = workflow.WithActivityOptions(ctx, ao)

	// deregisterOpts: single attempt, short timeout — cleanup should not block exit.
	deregAO := workflow.ActivityOptions{
		TaskList:               "syncal-task-list",
		ScheduleToStartTimeout: 2 * time.Minute,
		StartToCloseTimeout:    1 * time.Minute,
		RetryPolicy: &workflow.RetryPolicy{
			MaximumAttempts: 1,
		},
	}
	deregCtx := workflow.WithActivityOptions(ctx, deregAO)

	// On first run: register the webhook watch with the provider, then do an initial full sync.
	// If the calendar no longer exists (orphaned workflow after DB reset), terminate immediately.
	if regErr := workflow.ExecuteActivity(ctx, "RegisterWebhookActivity", calendarID).Get(ctx, nil); regErr != nil {
		workflow.GetLogger(ctx).Error("RegisterWebhookActivity failed — running without push webhooks (6h safety timer only)",
			zap.String("CalendarID", calendarID), zap.Error(regErr))
	}
	if err := workflow.ExecuteActivity(ctx, "SyncCalendarMailboxActivity", calendarID, "full_sync", time.Time{}).Get(ctx, nil); err != nil {
		if isCalendarNotFound(err) {
			workflow.GetLogger(ctx).Info("CalendarSyncWorkflow: calendar not found — terminating orphaned workflow", zap.String("CalendarID", calendarID))
			_ = workflow.ExecuteActivity(deregCtx, "DeregisterWebhookActivity", calendarID).Get(ctx, nil)
			return err
		}
	}

	signalChan := workflow.GetSignalChannel(ctx, SyncSignalName)
	revokedChan := workflow.GetSignalChannel(ctx, WatchRevokedSignalName)
	iterations := 0
	maxIterations := 100 // Prevent history growth. Continue-As-New.

	for iterations < maxIterations {
		var signaled bool
		var watchRevoked bool
		var enqueuedAt time.Time
		selector := workflow.NewSelector(ctx)

		// Wait for webhook notification signal.
		selector.AddReceive(signalChan, func(c workflow.Channel, more bool) {
			c.Receive(ctx, &enqueuedAt)
			signaled = true
		})

		// Wait for watch-revoked signal from the renewal workflow.
		selector.AddReceive(revokedChan, func(c workflow.Channel, more bool) {
			c.Receive(ctx, nil)
			watchRevoked = true
		})

		// Wait for 6-hour safety timeout (polling fallback).
		selector.AddFuture(workflow.NewTimer(ctx, 6*time.Hour), func(f workflow.Future) {})

		selector.Select(ctx)

		// NEW-10 FIX: drain any additional signals queued during the previous activity
		// (Cadence buffers them in the signal channel). Coalescing N pending signals
		// into a single sync prevents N consecutive sync activities — and N×provider
		// API calls — when a burst of webhooks arrives while the activity is running.
		if signaled && !watchRevoked {
			var extra time.Time
			for signalChan.ReceiveAsync(&extra) {
				// use the earliest enqueue time for most accurate SLO latency tracking
				if !extra.IsZero() && (enqueuedAt.IsZero() || extra.Before(enqueuedAt)) {
					enqueuedAt = extra
				}
			}
		}

		if watchRevoked {
			// Watch was unexpectedly revoked: re-register, reset sync state, then
			// perform a full resync so missed events and pending_inbound events are
			// caught and dispatched to the tenant's inbound webhooks.
			workflow.GetLogger(ctx).Info("CalendarSyncWorkflow: watch revoked — re-registering and resyncing",
				zap.String("CalendarID", calendarID))
			if err := workflow.ExecuteActivity(ctx, "HandleWatchRevocationActivity", calendarID).Get(ctx, nil); err != nil {
				workflow.GetLogger(ctx).Error("HandleWatchRevocationActivity failed", zap.String("CalendarID", calendarID), zap.Error(err))
			}
			if err := workflow.ExecuteActivity(ctx, "SyncCalendarMailboxActivity", calendarID, "watch_revoked_resync", time.Now()).Get(ctx, nil); err != nil {
				if isCalendarNotFound(err) {
					workflow.GetLogger(ctx).Info("CalendarSyncWorkflow: calendar not found — terminating orphaned workflow", zap.String("CalendarID", calendarID))
					_ = workflow.ExecuteActivity(deregCtx, "DeregisterWebhookActivity", calendarID).Get(ctx, nil)
					return err
				}
				workflow.GetLogger(ctx).Error("Sync after revocation failed", zap.String("CalendarID", calendarID), zap.Error(err))
			}
			iterations++
			continue
		}

		// Execute Sync Activity
		syncType := "safety_polling"
		if signaled {
			syncType = "webhook"
		}

		err := workflow.ExecuteActivity(ctx, "SyncCalendarMailboxActivity", calendarID, syncType, enqueuedAt).Get(ctx, nil)
		if err != nil {
			if isCalendarNotFound(err) {
				workflow.GetLogger(ctx).Info("CalendarSyncWorkflow: calendar not found — terminating orphaned workflow", zap.String("CalendarID", calendarID))
				_ = workflow.ExecuteActivity(deregCtx, "DeregisterWebhookActivity", calendarID).Get(ctx, nil)
				return err
			}
			workflow.GetLogger(ctx).Error("Sync activity failed", zap.String("CalendarID", calendarID), zap.Error(err))
		}

		iterations++
	}

	// Reset execution history to prevent storage bloat
	return workflow.NewContinueAsNewError(ctx, CalendarSyncWorkflow, calendarID)
}

// WebhookRenewalWorkflow runs as a durable loop that renews provider watches before they expire.
// OUTLOOK-1 / GOOGLE-3 FIX: uses provider-specific sleep durations.
// Google Watch: expires in 7 days → renew at day 5 (2-day safety margin).
// Outlook Subscription: expires in ~3 days → renew at day 1.5 (1.5-day safety margin).
// The workflow receives the provider via signal or re-reads it from the DB in the activity.
// We use a conservative 36-hour sleep so both providers are covered (Outlook wins).
func WebhookRenewalWorkflow(ctx workflow.Context, calendarID string) error {
	ao := workflow.ActivityOptions{
		TaskList:               "syncal-task-list",
		ScheduleToStartTimeout: 5 * time.Minute,
		StartToCloseTimeout:    2 * time.Minute,
		RetryPolicy: &workflow.RetryPolicy{
			InitialInterval:    5 * time.Second,
			BackoffCoefficient: 2.0,
			MaximumInterval:    2 * time.Minute,
			MaximumAttempts:    5,
		},
	}
	ctx = workflow.WithActivityOptions(ctx, ao)

	// 36 hours: safe for Outlook (expires ~72h, renew at 36h) and Google (expires 7d, renew at 36h).
	// This means Google is renewed every 1.5 days instead of every 5 days — extra renewals are cheap.
	err := workflow.Sleep(ctx, 36*time.Hour)
	if err != nil {
		return err
	}

	var wasRevoked bool
	err = workflow.ExecuteActivity(ctx, "RenewWebhookWatchActivity", calendarID).Get(ctx, &wasRevoked)
	if err != nil {
		workflow.GetLogger(ctx).Error("Webhook renewal failed", zap.String("CalendarID", calendarID), zap.Error(err))
	}

	// If the renewal detected an unexpected revocation (subscription was gone),
	// signal the sync workflow to do a full resync so missed events are caught.
	if wasRevoked {
		workflow.GetLogger(ctx).Info("WebhookRenewalWorkflow: revocation detected — signalling sync workflow",
			zap.String("CalendarID", calendarID))
		_ = workflow.SignalExternalWorkflow(ctx, "calendar-sync-"+calendarID, "", WatchRevokedSignalName, nil)
	}

	return workflow.NewContinueAsNewError(ctx, WebhookRenewalWorkflow, calendarID)
}
