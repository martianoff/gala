package lib

type NamedSelf = Named

type hiddenSelf = Hidden

func (g InGo) Copy() string { return "text" }

// A copy of the value, declared here.
func (c Coded) Copy() Coded {
	c.N += 10
	return c
}

// One whose result names the type by an alias.
func (c Renamed) Copy() RenamedSelf {
	c.N += 10
	return c
}

type RenamedSelf = Renamed
