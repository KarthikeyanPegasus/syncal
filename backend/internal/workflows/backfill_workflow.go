package workflows

import (
	"time"

	"go.uber.org/cadence/workflow"
	"go.uber.org/zap"
)

// HistoricalBackfillWorkflow fetches events from [fromTime, toTime] for a calendar
// that has already been bootstrapped. It performs a range-bound full sync without
// touching the existing sync token. NTH-2 fix.
//
// This workflow is one-shot (not a continuous loop): it completes after the backfill
// is done, success or failure.
func HistoricalBackfillWorkflow(ctx workflow.Context, calendarID string, fromTime, toTime time.Time) error {
	ao := workflow.ActivityOptions{
		TaskList:               "syncal-task-list",
		ScheduleToStartTimeout: 30 * time.Minute,
		StartToCloseTimeout:    20 * time.Minute,
		HeartbeatTimeout:       2 * time.Minute,
		RetryPolicy: &workflow.RetryPolicy{
			InitialInterval:    5 * time.Second,
			BackoffCoefficient: 2.0,
			MaximumInterval:    2 * time.Minute,
			MaximumAttempts:    3,
		},
	}
	ctx = workflow.WithActivityOptions(ctx, ao)

	err := workflow.ExecuteActivity(ctx, "HistoricalBackfillActivity", calendarID, fromTime, toTime).Get(ctx, nil)
	if err != nil {
		workflow.GetLogger(ctx).Error("Historical backfill failed",
			zap.String("CalendarID", calendarID),
			zap.Time("from", fromTime),
			zap.Time("to", toTime),
			zap.Error(err))
		return err
	}
	return nil
}

// ResolveConflictWorkflow resolves a single event conflict by accepting either the
// inbound or the outbound version. CONFLICT-1 fix.
func ResolveConflictWorkflow(ctx workflow.Context, eventID, calendarID, resolution string) error {
	ao := workflow.ActivityOptions{
		TaskList:               "syncal-task-list",
		ScheduleToStartTimeout: 5 * time.Minute,
		StartToCloseTimeout:    2 * time.Minute,
		RetryPolicy: &workflow.RetryPolicy{
			InitialInterval:    1 * time.Second,
			BackoffCoefficient: 2.0,
			MaximumInterval:    10 * time.Second,
			MaximumAttempts:    3,
		},
	}
	ctx = workflow.WithActivityOptions(ctx, ao)

	return workflow.ExecuteActivity(ctx, "ResolveEventConflictActivity", eventID, calendarID, resolution).Get(ctx, nil)
}
