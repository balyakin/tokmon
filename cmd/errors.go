package cmd

type ExitError struct {
	Code    int
	Message string
}

func (e *ExitError) Error() string {
	if e == nil {
		return ""
	}
	if e.Message == "" {
		return "exit"
	}
	return e.Message
}
