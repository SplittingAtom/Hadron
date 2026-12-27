package service

// InvalidFieldError reports that a field of a request holds a value that
// cannot be accepted. Its message starts with the field, and the index when
// the field is a list, as in "blocked_by[1]: no ticket HDN-999". Handlers map
// it to 400.
type InvalidFieldError struct {
	Field   string
	Message string
}

func (e *InvalidFieldError) Error() string {
	return e.Field + ": " + e.Message
}
