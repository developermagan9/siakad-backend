package audit

// Entry describes something worth recording in audit_log. Before/After are marshalled to JSON.
type Entry struct {
	ActorID  *string
	Action   string
	Entity   string
	EntityID string
	Before   any
	After    any
}

// Record is an audit_log row ready to insert.
type Record struct {
	ID         string
	ActorID    *string
	Action     string
	Entity     string
	EntityID   *string
	BeforeJSON *string
	AfterJSON  *string
	IPAddress  *string
	TraceID    *string
}
