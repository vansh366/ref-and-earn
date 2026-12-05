package main

import (
	"fmt"
	"math"
	"strconv"
	"strings"
)

// parseIDList turns "-1001111, -1002222" into []int64{-1001111, -1002222}.
// Empty input gives an empty list (no error).
func parseIDList(s string) ([]int64, error) {
	var ids []int64
	for _, part := range strings.Split(s, ",") {
		part = strings.TrimSpace(part)
		if part == "" {
			continue
		}
		id, err := strconv.ParseInt(part, 10, 64)
		if err != nil {
			return nil, fmt.Errorf("%q is not a valid numeric ID", part)
		}
		ids = append(ids, id)
	}
	return ids, nil
}

// parseReward reads a positive number, otherwise returns the default.
func parseReward(s string, def float64) float64 {
	s = strings.TrimSpace(s)
	if s == "" {
		return def
	}
	v, err := strconv.ParseFloat(s, 64)
	if err != nil || v <= 0 || math.IsNaN(v) || math.IsInf(v, 0) {
		return def
	}
	return v
}

// parseAmount reads a number that may be zero, otherwise returns the default.
func parseAmount(s string, def float64) float64 {
	s = strings.TrimSpace(s)
	if s == "" {
		return def
	}
	v, err := strconv.ParseFloat(s, 64)
	if err != nil || v < 0 || math.IsNaN(v) || math.IsInf(v, 0) {
		return def
	}
	return v
}
