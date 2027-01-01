import { requestJSON } from '@/lib/http'

export type ChunkPreviewMode = 'structure' | 'fixed'

export interface ChunkPreviewRequest {
  title: string
  content: string
  doc_kind?: string
  mode?: ChunkPreviewMode
}

export interface ChunkPreviewItem {
  index: number
  title: string
  content: string
  rune_count: number
  approx_tokens: number
}

export interface ChunkPreviewResponse {
  chunks: ChunkPreviewItem[]
  mode: ChunkPreviewMode
  total_chunks: number
  total_runes: number
}

export interface SearchLabRequest {
  query: string
  top_k?: number
  category?: string
}

export interface LabHit {
  doc_id: string
  chunk_id: string
  slug: string
  title: string
  category: string
  doc_kind: string
  content: string
  score: number
  match_type: string
}

export type EmbeddingMode = 'remote' | 'local_fallback'

export interface RetrievalStatus {
  embedding_mode: EmbeddingMode
  embedding_model: string
  rerank_enabled: boolean
  rerank_model: string
  vector_enabled: boolean
  vector_degraded: boolean
}

export interface SearchLabResponse {
  query: string
  top_k: number
  category: string
  keyword: LabHit[]
  vector: LabHit[]
  hybrid: LabHit[]
  latency_ms: Record<string, number>
  retrieval_status?: RetrievalStatus
}

export function getRetrievalStatus(token: string): Promise<RetrievalStatus> {
  return requestJSON<RetrievalStatus>('/api/v1/desk/knowledge/retrieval-status', {
    headers: {
      Authorization: `Bearer ${token}`,
    },
  })
}

export function previewChunks(token: string, payload: ChunkPreviewRequest): Promise<ChunkPreviewResponse> {
  return requestJSON<ChunkPreviewResponse>('/api/v1/desk/knowledge/chunk-preview', {
    method: 'POST',
    headers: {
      'Content-Type': 'application/json',
      Authorization: `Bearer ${token}`,
    },
    body: JSON.stringify(payload),
  })
}

export function runSearchLab(token: string, payload: SearchLabRequest): Promise<SearchLabResponse> {
  return requestJSON<SearchLabResponse>('/api/v1/desk/knowledge/search-lab', {
    method: 'POST',
    headers: {
      'Content-Type': 'application/json',
      Authorization: `Bearer ${token}`,
    },
    body: JSON.stringify(payload),
  })
}
