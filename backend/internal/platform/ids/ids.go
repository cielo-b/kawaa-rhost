// Package ids generates primary keys. UUIDv7 is time-ordered, so it indexes well
// and can be generated offline on devices without coordination.
package ids

import "github.com/google/uuid"

func New() uuid.UUID {
	return uuid.Must(uuid.NewV7())
}
