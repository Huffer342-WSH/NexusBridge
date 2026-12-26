package core

import "nexusbridge/internal/stringutil"

func firstNonEmpty(values ...string) string {
	return stringutil.FirstNonEmpty(values...)
}
