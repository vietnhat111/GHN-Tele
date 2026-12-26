//go:build !windows

package temcheck

import "errors"

var errOS = errors.New("chỉ xem được trên Windows")

func Probe() (l Look, w, h int, err error) { return l, 0, 0, errOS }

func TestPage() error { return errOS }
