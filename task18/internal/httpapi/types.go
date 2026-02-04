package httpapi

import (
	"errors"
	"strconv"
	"time"
)

var errBadDate = errors.New("invalid date, expected YYYY-MM-DD")

const dateLayout = "2006-01-02"

func parseDate(s string) (time.Time, error) {
	t, err := time.Parse(dateLayout, s)
	if err != nil {
		return time.Time{}, errBadDate
	}
	return t.UTC(), nil
}

func formatDate(t time.Time) string {
	return t.In(time.UTC).Format(dateLayout)
}

func parseInt64(s string) (int64, error) {
	return strconv.ParseInt(s, 10, 64)
}

type eventResponse struct {
	ID     int64  `json:"id"`
	UserID int64  `json:"user_id"`
	Date   string `json:"date"`
	Event  string `json:"event"`
}

type resultEnvelope struct {
	Result any `json:"result"`
}

type errorEnvelope struct {
	Error string `json:"error"`
}
