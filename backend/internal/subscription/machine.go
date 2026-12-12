package subscription

import (
	"strconv"
	"time"
)

// States (Doc 08 §6). due: the renewal invoice is out. grace: the renewal date has passed, everything still works.
const (
	Trial    = "trial"
	Active   = "active"
	Due      = "due"
	Grace    = "grace"
	Expired  = "expired"
	Archived = "archived"
)

const (
	invoiceBefore = 15 * 24 * time.Hour
	graceFor      = 7 * 24 * time.Hour
	finalAfter    = 90 * 24 * time.Hour // after expiry: last notice, then the Owner may archive
)

// remindAt are the days before renewal on which the admins hear about it.
var remindAt = []int{1, 3, 7, 15}

// phase is the state the clock alone puts a subscription in. It never moves one forward past a payment.
func phase(status string, renews, now time.Time) string {
	switch {
	case status == Expired || status == Archived:
		return status
	case !now.Before(renews.Add(graceFor)):
		return Expired
	case !now.Before(renews):
		return Grace
	}
	return status
}

func ended(status string, renews, now time.Time) bool {
	p := phase(status, renews, now)
	return p == Expired || p == Archived
}

// invoiceDue: the renewal invoice goes out 15 days ahead, once.
func invoiceDue(status string, renews, now time.Time) bool {
	return (status == Trial || status == Active) && !now.Before(renews.Add(-invoiceBefore))
}

func day(t time.Time) time.Time {
	y, m, d := t.In(india).Date()
	return time.Date(y, m, d, 0, 0, 0, 0, india)
}

// daysLeft counts calendar days in India until renewal; negative once it has passed.
func daysLeft(renews, now time.Time) int {
	return int(day(renews).Sub(day(now)).Hours() / 24)
}

// reminder is the one to send now, if any: the nearest of 15, 7, 3 and 1 days that has been reached.
// A day the daily run missed is skipped, not sent late.
func reminder(status string, renews, now time.Time) string {
	if status != Trial && status != Active && status != Due {
		return ""
	}
	if !now.Before(renews) {
		return ""
	}
	left := max(daysLeft(renews, now), 1)
	for _, d := range remindAt {
		if left <= d {
			return "d" + strconv.Itoa(d)
		}
	}
	return ""
}

// next is the end of one more cycle.
func next(from time.Time, cycle string) time.Time {
	if cycle == "monthly" {
		return from.AddDate(0, 1, 0)
	}
	return from.AddDate(1, 0, 0)
}
