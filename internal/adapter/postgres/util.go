package postgres

import (
	"encoding/json"

	"github.com/google/uuid"
	"gorm.io/gorm"
)

func newUUID() string { return uuid.NewString() }

// jsonValue encodes a map for an Updates() call, where the struct tag's JSON serializer does not apply.
func jsonValue(v map[string]string) any {
	if v == nil {
		return gorm.Expr("NULL")
	}
	b, err := json.Marshal(v)
	if err != nil {
		return gorm.Expr("NULL")
	}
	return string(b)
}
