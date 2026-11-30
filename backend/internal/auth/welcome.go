package auth

import (
	"context"
	"log"
	"time"
)

// WelcomeScheduler schedules the welcome emails (#370) for a person who opted
// in to promotional email. The campaign package implements it; auth only says
// when. It must be idempotent: scheduling the same person twice sends nothing
// twice.
type WelcomeScheduler interface {
	ScheduleWelcome(ctx context.Context, userID string, start time.Time) error
}

// scheduleWelcome is best effort: the sign-up or confirmation has already
// worked, and the worker checks consent again before every email anyway.
func scheduleWelcome(ctx context.Context, w WelcomeScheduler, userID string, start time.Time) {
	if w == nil {
		return
	}
	if err := w.ScheduleWelcome(ctx, userID, start); err != nil {
		log.Printf("welcome_schedule_failed user=%s err=%v", userID, err)
	}
}
