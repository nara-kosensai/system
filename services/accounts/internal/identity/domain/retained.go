package domain

import (
	"errors"
	"time"
)

// RetainedMaxAge は、KOS が送った「まだ使う」一覧を休眠に使ってよい最長の古さ（03-FR-72）。
// これより古い（または一度も来ていない）一覧では、休眠は何も変えない。
const RetainedMaxAge = 48 * time.Hour

// RetainedFutureSkew は、一覧の作られた時刻が今より未来でもよい幅（KOS と accounts の時計のずれ）
const RetainedFutureSkew = 5 * time.Minute

var (
	// ErrRetainedInvalid は一覧が決まりに合わない（空・作られた時刻がない・未来すぎる）
	ErrRetainedInvalid = errors.New("identity: retained list is invalid")
	// ErrRetainedStale は一覧がない、または RetainedMaxAge より古い（休眠を行わない）
	ErrRetainedStale = errors.New("identity: retained list is missing or stale")
	// ErrRetainedOlder は、今の一覧より古い一覧が後から来た（送る順が逆になった）
	ErrRetainedOlder = errors.New("identity: retained list is older than the stored one")
)
