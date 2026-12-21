package core

import "fmt"

const (
	// TaskCollabDefaultPageLimit is the default page size for task comment
	// and activity lists.
	TaskCollabDefaultPageLimit = 50
	// TaskCollabMaxPageLimit bounds one task comment or activity page.
	TaskCollabMaxPageLimit = 200
)

// NormalizeTaskCollabPage bounds and defaults task comment/activity pagination.
func NormalizeTaskCollabPage(limit, offset int32) (int, int, error) {
	if offset < 0 {
		return 0, 0, fmt.Errorf("offset must be non-negative")
	}
	if limit < 0 {
		return 0, 0, fmt.Errorf("limit must be non-negative")
	}
	if limit == 0 {
		limit = TaskCollabDefaultPageLimit
	}
	if limit > TaskCollabMaxPageLimit {
		return 0, 0, fmt.Errorf("limit must be at most %d", TaskCollabMaxPageLimit)
	}
	return int(limit), int(offset), nil
}
