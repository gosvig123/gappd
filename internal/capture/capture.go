package capture

import (
	"encoding/json"
	"fmt"
	"os/exec"
)

type Device struct {
	UID       string `json:"uid"`
	Name      string `json:"name"`
	IsDefault bool   `json:"isDefault"`
}

func ListAudioDevices() ([]Device, error) {
	bin, err := findCaptureBinary()
	if err != nil {
		return nil, err
	}
	out, err := exec.Command(bin, "--list-devices").Output()
	if err != nil {
		return nil, fmt.Errorf("list devices: %w", err)
	}
	var devices []Device
	if err := json.Unmarshal(out, &devices); err != nil {
		return nil, fmt.Errorf("read device list: %w", err)
	}
	if len(devices) == 0 {
		return nil, fmt.Errorf("no audio devices found")
	}
	return devices, nil
}
