package session

import (
	"fmt"
	"os"
	"regexp"
	"strconv"
	"strings"
	"time"
)

var invalidChars = regexp.MustCompile(`[^a-zA-Z0-9._-]`)

func Resolve(processStart time.Time) string {
	if v := os.Getenv("TOKMON_SESSION"); v != "" {
		return Normalize(v)
	}
	utc := time.Now().UTC().Format("2006-01-02")
	pid := os.Getpid()
	start := processStart.UTC().Unix()
	return Normalize(fmt.Sprintf("%s-%d-%d", utc, pid, start))
}

func Normalize(in string) string {
	out := invalidChars.ReplaceAllString(strings.TrimSpace(in), "-")
	if len(out) > 128 {
		out = out[:128]
	}
	if out == "" {
		out = "session-" + strconv.FormatInt(time.Now().UTC().Unix(), 10)
	}
	return out
}
