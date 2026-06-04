package workflows

import (
	"context"
	"log"
	"os"
	"strconv"
	"time"

	"go.uber.org/cadence/workflow"
)

// RetentionCleanupWorkflow deletes events outside the retention window and
// recomputes conflict_count for any affected calendar.
// Cadence re-runs it automatically on the CronSchedule set at StartWorkflow time.
func RetentionCleanupWorkflow(ctx workflow.Context) error {
	ao := workflow.ActivityOptions{
		TaskList:               "syncal-task-list",
		ScheduleToStartTimeout: 10 * time.Minute,
		StartToCloseTimeout:    10 * time.Minute,
		RetryPolicy: &workflow.RetryPolicy{
			InitialInterval:    30 * time.Second,
			BackoffCoefficient: 2.0,
			MaximumInterval:    5 * time.Minute,
			MaximumAttempts:    3,
		},
	}
	return workflow.ExecuteActivity(
		workflow.WithActivityOptions(ctx, ao),
		"RetentionCleanupActivity",
	).Get(ctx, nil)
}

// RetentionCleanupActivity is the activity that does the actual DB work.
func (a *Activities) RetentionCleanupActivity(ctx context.Context) error {
	if a.DB == nil {
		log.Println("[retention] no DB — skipping")
		return nil
	}

	futureMonths := 12
	if v := os.Getenv("RETENTION_FUTURE_MONTHS"); v != "" {
		if n, err := strconv.Atoi(v); err == nil && n > 0 {
			futureMonths = n
		}
	}

	now := time.Now().UTC()
	pastBound := now.AddDate(0, -3, 0)
	futureBound := now.AddDate(0, futureMonths, 0)

	rows, err := a.DB.QueryContext(ctx, `
		SELECT DISTINCT calendar_id FROM events
		WHERE end_time < $1 OR end_time > $2
	`, pastBound, futureBound)
	if err != nil {
		return err
	}
	var calendarIDs []string
	for rows.Next() {
		var id string
		if rows.Scan(&id) == nil {
			calendarIDs = append(calendarIDs, id)
		}
	}
	rows.Close()

	res, err := a.DB.ExecContext(ctx, `
		DELETE FROM events WHERE end_time < $1 OR end_time > $2
	`, pastBound, futureBound)
	if err != nil {
		return err
	}
	deleted, _ := res.RowsAffected()
	log.Printf("[retention] deleted %d events (past=%s future=%s)",
		deleted, pastBound.Format(time.RFC3339), futureBound.Format(time.RFC3339))

	for _, calID := range calendarIDs {
		_, _ = a.DB.ExecContext(ctx, `
			UPDATE calendars SET conflict_count = (
				SELECT COUNT(*) FROM events WHERE calendar_id = $1 AND sync_state = 'conflict'
			) WHERE id = $1
		`, calID)
	}
	if len(calendarIDs) > 0 {
		log.Printf("[retention] recomputed conflict_count for %d calendars", len(calendarIDs))
	}
	return nil
}
