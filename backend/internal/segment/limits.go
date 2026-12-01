package segment

// Limits on a segment rule (DECISIONS #44). A rule over any limit is rejected,
// never truncated.
const (
	MaxBodyBytes  = 16 * 1024
	MaxGroupDepth = 3
	MaxConditions = 10
	MinDays       = 1
	MaxDays       = 365
	MaxValues     = 20
	MaxValueRunes = 64

	// maxJSONDepth bounds raw JSON nesting before any node is interpreted:
	// three groups, their child arrays, a condition object and its values array.
	maxJSONDepth = 2*MaxGroupDepth + 2
)
