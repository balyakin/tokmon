package cmd

import (
	"fmt"
	"os"
	"time"

	"github.com/evgenybalyakin/tokmon/internal/store"
)

type scopeFlags struct {
	Session string
	Today   bool
	Week    bool
	All     bool
}

func (s scopeFlags) Validate() error {
	count := 0
	if s.Today {
		count++
	}
	if s.Week {
		count++
	}
	if s.All {
		count++
	}
	if count > 1 {
		return fmt.Errorf("only one of --today, --week, --all can be used")
	}
	return nil
}

func (s scopeFlags) Label(now time.Time) string {
	if s.Session != "" {
		return "session " + s.Session
	}
	if s.All {
		return "all"
	}
	if s.Week {
		return now.Format("2006-01-02") + " week"
	}
	return now.Format("2006-01-02")
}

func (s scopeFlags) ToFilter(now time.Time, loc *time.Location) store.QueryFilter {
	filter := store.QueryFilter{Desc: false}
	if s.Session != "" {
		filter.SessionID = &s.Session
	}
	if s.All {
		return filter
	}

	t := now.In(loc)
	if s.Week {
		weekday := int(t.Weekday())
		if weekday == 0 {
			weekday = 7
		}
		startLocal := time.Date(t.Year(), t.Month(), t.Day(), 0, 0, 0, 0, loc).AddDate(0, 0, -(weekday - 1))
		endLocal := startLocal.AddDate(0, 0, 7).Add(-time.Nanosecond)
		from := startLocal.UTC()
		to := endLocal.UTC()
		filter.From = &from
		filter.To = &to
		return filter
	}

	// default and explicit --today are equivalent.
	startLocal := time.Date(t.Year(), t.Month(), t.Day(), 0, 0, 0, 0, loc)
	endLocal := startLocal.AddDate(0, 0, 1).Add(-time.Nanosecond)
	from := startLocal.UTC()
	to := endLocal.UTC()
	filter.From = &from
	filter.To = &to
	return filter
}

func loadTimezone() (*time.Location, error) {
	if tz := os.Getenv("TOKMON_TZ"); tz != "" {
		loc, err := time.LoadLocation(tz)
		if err != nil {
			return nil, fmt.Errorf("load TOKMON_TZ %q: %w", tz, err)
		}
		return loc, nil
	}
	return time.Local, nil
}
