package test

// Inner is a slice type; the Size of Bag, an alias of it, is declared in GALA.
type Inner []int

func NewInner() Inner { return Inner{1, 2, 3} }
