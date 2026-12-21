package api

import (
	"net/url"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"
)

// Append only fixed predicates. Every value is a bind parameter, including
// the free-text search, which treats SQL pattern characters literally.
func historyFilters(raw string, role string, args []any) (string, []any, error) {
	q, err := url.ParseQuery(raw)
	if err != nil {
		return "", nil, invalid
	}
	for _, key := range []string{"cursor", "limit", "filter", "author", "verdict", "date", "rule"} {
		if len(q[key]) > 1 {
			return "", nil, invalid
		}
	}
	var where strings.Builder
	bind := func(v any) string {
		args = append(args, v)
		return "$" + strconv.Itoa(len(args))
	}
	for _, field := range []string{"filter", "author"} {
		value := q.Get(field)
		if strings.ContainsRune(value, 0) || !utf8.ValidString(value) || utf8.RuneCountInString(value) > 80 {
			return "", nil, invalid
		}
	}
	if filter := strings.ToLower(strings.TrimSpace(q.Get("filter"))); filter != "" {
		param := bind(filter)
		where.WriteString("AND (")
		for i, column := range []string{"r.id::text", "r.base_sha", "r.head_sha", "r.seed::text", "r.status", "r.verdict"} {
			if i != 0 {
				where.WriteString(" OR ")
			}
			where.WriteString("strpos(" + column + "," + param + ")>0")
		}
		where.WriteString(") ")
	}
	if author := q.Get("author"); author != "" {
		where.WriteString("AND r.actor_id=(SELECT id FROM users WHERE name=" + bind(author) + ") ")
	}
	if verdict := q.Get("verdict"); verdict != "" {
		switch verdict {
		case "pass", "review", "blocking", "incomplete":
			where.WriteString("AND r.verdict=" + bind(verdict) + " ")
		default:
			return "", nil, invalid
		}
	}
	if day := q.Get("date"); day != "" {
		start, err := time.Parse(time.DateOnly, day)
		if err != nil || start.Year() < 1 {
			return "", nil, invalid
		}
		where.WriteString("AND r.created_at>=" + bind(start) + " AND r.created_at<" + bind(start.AddDate(0, 0, 1)) + " ")
	}
	if rule := q.Get("rule"); rule != "" {
		if !authorized(role, "evidence") {
			return "", nil, denied
		}
		if rule != "selected-city" {
			return "", nil, invalid
		}
		where.WriteString("AND p.report_id IS NOT NULL AND EXISTS(SELECT FROM findings f WHERE (f.org_id,f.run_id)=(r.org_id,r.id) AND f.rule=" + bind(rule) + ") ")
	}
	return where.String(), args, nil
}
