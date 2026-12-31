// Package bridge declares Go structs with state GALA cannot see.
package bridge

// Session holds its state in an unexported field.
type Session struct{ token string }

func NewSession(token string) Session { return Session{token: token} }

func (s Session) Token() string { return s.token }

// Report mixes exported and unexported fields; its Err may be nil.
type Report struct {
	Id   int
	Err  error
	tags []string
}

func NewReport(id int, tags ...string) Report { return Report{Id: id, tags: tags} }

func (r Report) Tags() int { return len(r.tags) }
