import { shell } from 'electron'
import { createSecureStore } from '../electron-secure-store'
import { selectedFixtureProfile } from '../selected-fixture-profile'
import { linearClientId } from '../service-config'
import { fixtureLinear } from './fixture-linear'
import { LinearService, type LinearDocument } from './linear'

let instance: LinearService | null = null

export function linear(): LinearService {
  instance ??= new LinearService({
    clientId: linearClientId(), store: createSecureStore<LinearDocument>('linear.enc'),
    openExternal: (url) => shell.openExternal(url, { activate: true }),
    ...(selectedFixtureProfile() ? fixtureLinear() : {}),
  })
  return instance
}
