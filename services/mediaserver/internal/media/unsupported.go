package media

import "errors"

// ErrUnsupported is a control the device does not have, which castor makes another way where it can.
var ErrUnsupported = errors.New("the device does not have this control")
