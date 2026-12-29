package nofollow

import "errors"

// ErrElsewhere is returned for a path that leads to another machine or a device.
var ErrElsewhere = errors.New("its link leads to another machine or a device, and cg doesn't follow it there")

// ErrLinks is returned for a path with a link that can't be read, or that is written
// in a way that doesn't say for sure where it leads.
var ErrLinks = errors.New("cg can't tell where its link leads")
