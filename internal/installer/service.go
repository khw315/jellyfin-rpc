package installer

import "io"

// ServiceManager abstracts OS-specific background service lifecycle (OCP / LSP / DIP).
type ServiceManager interface {
	Stop() error
	StartExisting() (bool, error)
	Install() error
	Uninstall() error
}

// NewServiceManager returns the native ServiceManager for the current OS.
func NewServiceManager(info PlatformInfo, dl Downloader, out io.Writer) ServiceManager {
	return newPlatformServiceManager(info, dl, out)
}
