package sortplan

import "github.com/claudioed/linehaul-transportation/internal/domain/shared"

// SortPlanPublished is raised when a plan is published or replaced; it carries
// the whole plan.
type SortPlanPublished struct {
	shared.Header
	NodeID  string
	Date    string
	Entries []Entry
}

// EventName returns "SortPlanPublished".
func (SortPlanPublished) EventName() string { return "SortPlanPublished" }

// Entity returns "sortplan".
func (SortPlanPublished) Entity() string { return "sortplan" }

// SubjectID returns nodeId:date.
func (e SortPlanPublished) SubjectID() string { return e.NodeID + ":" + e.Date }

var _ shared.Event = SortPlanPublished{}
