import { useOutletContext } from 'react-router-dom'
import type { OperatorLoginResponse, OperatorProfile, Principal } from '@/lib/types'

export interface DeskOutletContext {
  token: string
  operator: Principal | null
  profile: OperatorProfile | null
  openOnboarding: () => void
  openVisitorPreview: () => void
  onTokenRotated: (pair: OperatorLoginResponse) => void
}

export function useDeskContext(): DeskOutletContext {
  return useOutletContext<DeskOutletContext>()
}
