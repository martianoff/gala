package lib

// Counted is a map, Placed a struct.
type Counted interface{ ~map[string]int }

type Placed interface{ ~struct{ X, Y int } }
