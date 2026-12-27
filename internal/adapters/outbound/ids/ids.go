// Package ids is the UUID-backed ports.IDGenerator.
package ids

import (
	"github.com/google/uuid"

	"github.com/claudioed/linehaul-transportation/internal/domain/container"
	"github.com/claudioed/linehaul-transportation/internal/domain/load"
	"github.com/claudioed/linehaul-transportation/internal/domain/misroute"
)

// UUID mints ids of the form load-<uuid>, container-<uuid> and
// misroute-<uuid>.
type UUID struct{}

// NewLoadID implements ports.IDGenerator.
func (UUID) NewLoadID() load.ID { return load.ID("load-" + uuid.NewString()) }

// NewContainerID implements ports.IDGenerator.
func (UUID) NewContainerID() container.ID { return container.ID("container-" + uuid.NewString()) }

// NewMisrouteID implements ports.IDGenerator.
func (UUID) NewMisrouteID() misroute.ID { return misroute.ID("misroute-" + uuid.NewString()) }
