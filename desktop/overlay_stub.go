//go:build !windows && !darwin

package main

import "sync"

type OverlayHost struct {
	quitCh   chan struct{}
	stopOnce sync.Once
}

func NewOverlayHost(_ *AppController) *OverlayHost {
	return &OverlayHost{quitCh: make(chan struct{})}
}

func (o *OverlayHost) Run() error {
	<-o.quitCh
	return nil
}

func (o *OverlayHost) RequestSync() {}

func (o *OverlayHost) RequestResetPosition() {}

func (o *OverlayHost) Stop() {
	o.stopOnce.Do(func() {
		close(o.quitCh)
	})
}
