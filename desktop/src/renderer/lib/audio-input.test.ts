import assert from 'node:assert/strict'
import test from 'node:test'
// @ts-ignore Node type stripping requires explicit TypeScript extension.
import { audioInput } from './audio-input.ts'

test('the audio input is the chosen microphone while connected, else the macOS default, never the first one', () => {
  const iphone = { uid: 'iphone', name: 'iPhone Microphone', isDefault: false }
  const headset = { uid: 'headset', name: 'Headset', isDefault: true }
  assert.equal(audioInput({ devices: [iphone, headset], device: '' }), headset)
  assert.equal(audioInput({ devices: [iphone, headset], device: 'iphone' }), iphone)
  assert.equal(audioInput({ devices: [headset], device: 'iphone' }), headset)
  assert.equal(audioInput({ devices: [], device: '' }), undefined)
})
