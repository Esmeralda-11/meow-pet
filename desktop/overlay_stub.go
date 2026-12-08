//go:build !windows && !darwin

package main

type OverlayHost struct {
	quitCh chan struct{}
}

func NewOverlayHost(ctrl *AppController) *OverlayHost {
	return &OverlayHost{quitCh: make(chan struct{})}
}

func (o *OverlayHost) Run() error {
	<-o.quitCh
	return nil
}

func (o *OverlayHost) RequestSync() {}

func (o *OverlayHost) RequestResetPosition() {}

func (o *OverlayHost) ClearSubagentOverrides() {}

func (o *OverlayHost) PresentApprovalDialog(req ApprovalRequest) {}

func (o *OverlayHost) Stop() {
	select {
	case <-o.quitCh:
	default:
		close(o.quitCh)
	}
}
