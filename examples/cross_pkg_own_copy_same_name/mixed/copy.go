package lib

import "martianoff/gala/examples/cross_pkg_own_copy_same_name/other"

// Copy gives the Doc of another package named lib: no copy of the value.
func (d Doc) Copy() lib.Doc { return lib.MakeDoc() }
