import type { Device } from '../../shared/contracts'

/** The microphone a recording uses: the chosen one while it is connected, else the macOS input device. */
export function audioInput({ devices, device }: { devices: Device[]; device: string }): Device | undefined {
  return devices.find((item) => item.uid === device) ?? devices.find((item) => item.isDefault)
}
