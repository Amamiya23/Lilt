//go:build !(windows && (amd64 || arm64))

package audio

import "time"

func listOutputDevices() ([]OutputDevice, error) {
	return nil, nil
}

func openDeviceWithConfig(ahead time.Duration, rate int, _ string, _ bool) (device, int, int, error) {
	return openDevice(ahead, rate)
}

func ensureEndpointWatcher() {}
