export { visitorApi } from './api/visitorApi'
export { embedPublicApi } from './api/embedPublicApi'
import { deskCoreApi } from './api/deskCoreApi'
import { deskOpsApi } from './api/deskOpsApi'

export const deskApi = {
  ...deskCoreApi,
  ...deskOpsApi,
}
