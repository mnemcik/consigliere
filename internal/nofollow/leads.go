package nofollow

import "errors"

// ErrElsewhere is returned for a path that leads to another machine or a device.
var ErrElsewhere = errors.New("its link leads to another machine or a device, and cg doesn't follow it there")

// ErrLinks is returned for a path whose links can't be followed to their end.
var ErrLinks = errors.New("its links can't be followed to their end")
