import { useCallback, useState } from 'react'
import { storefrontApi } from '@/lib/storefrontApi'
import type {
  StorefrontCatalogItem,
  StorefrontCustomer,
  StorefrontOrder,
  StorefrontOrderTab,
  StorefrontSessionMode,
} from '@/lib/storefrontTypes'

export function useStorefront() {
  const [sessionMode, setSessionMode] = useState<StorefrontSessionMode>('guest')
  const [customer, setCustomer] = useState<StorefrontCustomer | undefined>(undefined)
  const [generatedCreds, setGeneratedCreds] = useState<{ handle: string; password: string } | null>(null)
  const [catalog, setCatalog] = useState<StorefrontCatalogItem[]>([])
  const [loadingCatalog, setLoadingCatalog] = useState(false)
  const [wecomKfUrl, setWecomKfUrl] = useState('')
  const [customerOrders, setCustomerOrders] = useState<StorefrontOrder[]>([])
  const [orderViewTab, setOrderViewTab] = useState('all')
  const [serverTabs, setServerTabs] = useState<StorefrontOrderTab[] | null>(null)
  const [loadingOrders, setLoadingOrders] = useState(false)

  const refreshCatalog = useCallback(async () => {
    setLoadingCatalog(true)
    try {
      const res = await storefrontApi.listCatalog('all')
      setCatalog(res.items ?? [])
      if (res.wecom_kf_url) {
        setWecomKfUrl(res.wecom_kf_url)
      }
    } catch {
      // ignore transient catalog error
    } finally {
      setLoadingCatalog(false)
    }
  }, [])

  const refreshCustomerOrders = useCallback(async (tok: string, tab = 'all') => {
    if (!tok) return
    setLoadingOrders(true)
    try {
      const res = await storefrontApi.listOrders(tok, tab)
      setCustomerOrders(res.orders ?? [])
      if (res.tabs?.length) {
        setServerTabs(res.tabs)
      }
    } catch {
      setCustomerOrders([])
    } finally {
      setLoadingOrders(false)
    }
  }, [])

  return {
    sessionMode,
    setSessionMode,
    customer,
    setCustomer,
    generatedCreds,
    setGeneratedCreds,
    catalog,
    loadingCatalog,
    wecomKfUrl,
    setWecomKfUrl,
    customerOrders,
    setCustomerOrders,
    orderViewTab,
    setOrderViewTab,
    serverTabs,
    loadingOrders,
    refreshCatalog,
    refreshCustomerOrders,
  }
}
