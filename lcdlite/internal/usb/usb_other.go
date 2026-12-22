//go:build !windows

package usb

import "lcdlite/internal/proto"

func List() ([]Candidate, error)                    { return nil, ErrUnsupportedOS }
func Open(vid, pid uint16) (proto.Transport, error) { return nil, ErrUnsupportedOS }
