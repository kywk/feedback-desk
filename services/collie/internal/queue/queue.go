package queue

import "errors"

var ErrFenced = errors.New("inactive lease, input or writer")
