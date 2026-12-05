import { useCallback, useEffect, useRef, useState } from 'react'
import {
  type PendingLocalImage,
  createPendingLocalImages,
  revokePendingLocalImages,
} from '@/lib/imageFiles'

export function usePendingLocalImages() {
  const [pendingImages, setPendingImages] = useState<PendingLocalImage[]>([])
  const pendingImagesRef = useRef<PendingLocalImage[]>([])

  useEffect(() => {
    pendingImagesRef.current = pendingImages
  }, [pendingImages])

  useEffect(() => {
    return () => {
      revokePendingLocalImages(pendingImagesRef.current)
    }
  }, [])

  const clearPendingImages = useCallback(() => {
    setPendingImages((prev) => {
      revokePendingLocalImages(prev)
      return []
    })
  }, [])

  const addPendingImages = useCallback((files: File[]) => {
    if (files.length === 0) return
    const next = createPendingLocalImages(files)
    setPendingImages((prev) => [...prev, ...next])
  }, [])

  const removePendingImage = useCallback((id: string) => {
    setPendingImages((prev) => {
      const target = prev.find((x) => x.id === id)
      if (target) revokePendingLocalImages([target])
      return prev.filter((x) => x.id !== id)
    })
  }, [])

  return {
    pendingImages,
    setPendingImages,
    addPendingImages,
    removePendingImage,
    clearPendingImages,
  }
}
