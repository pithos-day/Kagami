// Package xmath は、標準ライブラリにない小さな計算で、いくつかの package が使うもの
package xmath

import "time"

// FloorDiv は a / b を負の方へ切り捨てる（Go の / は 0 の方へ切り捨てるので、負の数で 1 ずれる）
func FloorDiv[T int32 | int64](a, b T) T {
	q := a / b
	if a%b != 0 && (a < 0) != (b < 0) {
		q--
	}
	return q
}

// MaxTime は a と b の遅い方
func MaxTime(a, b time.Time) time.Time {
	if a.After(b) {
		return a
	}
	return b
}

// MinTime は a と b の早い方
func MinTime(a, b time.Time) time.Time {
	if a.Before(b) {
		return a
	}
	return b
}

// Abs は v の絶対値
func Abs[T int | int64](v T) T {
	if v < 0 {
		return -v
	}
	return v
}
