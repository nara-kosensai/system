package pg

import (
	"time"

	"github.com/google/uuid"

	"github.com/fumikun/hr/services/accounts/internal/totp/app"
)

func appFactor(person uuid.UUID, enc []byte, at time.Time) app.Factor {
	return app.Factor{PersonID: person, SecretEnc: enc, CreatedAt: at}
}
