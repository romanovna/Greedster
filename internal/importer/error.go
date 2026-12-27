package importer

import "fmt"

// Error is why a file does not import. Text is Russian like every UI string; ui translates it through its tr table.
type Error struct {
	Text string // a fmt format and ui's tr key
	Args []any
}

func (e *Error) Error() string { return fmt.Sprintf(e.Text, e.Args...) }

func fail(text string, args ...any) error { return &Error{text, args} }
