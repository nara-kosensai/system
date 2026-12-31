package domain

// QueueState は審査の一覧で見る状態（見直し案の「審査待ち」「直し待ち」「終わった」）。
type QueueState string

const (
	// QueueWaiting は審査を待っている（提出済・審査中）
	QueueWaiting QueueState = "waiting"
	// QueueFixing は団体の直し待ち（差し戻し）
	QueueFixing QueueState = "fixing"
	// QueueDone は終わった（承認済・却下）
	QueueDone QueueState = "done"
)

// StateOf は提出の状態を一覧の状態にする。下書きや未着手は一覧に出さないので ok=false。
func StateOf(status string) (QueueState, bool) {
	switch status {
	case StatusSubmitted, StatusReviewing:
		return QueueWaiting, true
	case StatusReturned:
		return QueueFixing, true
	case StatusApproved, StatusRejected:
		return QueueDone, true
	}
	return "", false
}
