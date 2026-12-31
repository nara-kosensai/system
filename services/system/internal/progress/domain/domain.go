// Package domain は高専祭アプリのタイムテーブルの遅延（SPEC-02 段6の一部）。
package domain

import "errors"

// MaxDelayMinutes はアプリ側の上限（server/src/progress/source.ts の MAX_DELAY_MINUTES と同じ）。
const MaxDelayMinutes = 720

// ErrInvalidKey は時間割にないキーのとき。
var ErrInvalidKey = errors.New("progress: not in the timetable")

// ErrInvalidDelay は遅延の値が 0〜MaxDelayMinutes の整数でないとき。
var ErrInvalidDelay = errors.New("progress: delay must be an integer from 0 to 720 minutes")

// Slot は時間割の1枠。
type Slot struct {
	Key, Date, DateLabel, Venue, Title, StartTime, EndTime string
}

// Known は時間割にキーがあるか。
func Known(key string) bool {
	for _, s := range Timetable {
		if s.Key == key {
			return true
		}
	}
	return false
}

// CheckDelay は遅延の値を検査する（キー・値のどちらかが誤りなら ErrInvalidKey か ErrInvalidDelay）。
func CheckDelay(key string, minutes int) error {
	if !Known(key) {
		return ErrInvalidKey
	}
	if minutes < 0 || minutes > MaxDelayMinutes {
		return ErrInvalidDelay
	}
	return nil
}
