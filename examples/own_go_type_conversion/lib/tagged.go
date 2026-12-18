package lib

// Tagged is a Go slice type of a hand-written Go file of the GALA package lib.
type Tagged []string

// Span is a Go struct type of the same file.
type Span struct{ From, To int }

// Bounds is a Go struct type of Span's layout.
type Bounds struct{ From, To int }

type box struct{ V int }

// Box is a Go alias of a struct of one field.
type Box = box
