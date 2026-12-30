package fsbrowser

import "time"

func unixMillis(value time.Time) int64 {
	if value.IsZero() {
		return 0
	}
	return value.UnixMilli()
}

func errString(err error) string {
	if err == nil {
		return ""
	}
	return err.Error()
}
