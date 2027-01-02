package test

// Inner is a slice type; the Size of Bag, an alias of it, is declared in GALA.
type Inner []int

func NewInner() Inner { return Inner{1, 2, 3} }

// Deep is one too, with a Size on an alias of an alias.
type Deep []int

func NewDeep() Deep { return Deep{1, 2, 3} }

// Plain has no Size.
type Plain []int

func NewPlain() Plain { return Plain{1, 2, 3} }

// Limited has one that takes an argument.
type Limited []int

func NewLimited() Limited { return Limited{1, 2, 3} }
