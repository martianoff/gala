package lib

// Inner gets a Size method in GALA, on an alias.
type Inner []int

// Raw has no Size method.
type Raw []string

// Sized has one of its own.
type Sized []int

func (s Sized) Size() int { return 7 }

func NewInner() Inner { return Inner{1, 2, 3} }

func NewRaw() Raw { return Raw{"a", "b"} }

func NewSized() Sized { return Sized{1} }
