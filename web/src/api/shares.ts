import { apiRequest } from './client'
import { Share, PublicShareInfo, PublicShareFilesResponse } from '../types'

export async function createShare(path: string, includeSubdirs?: boolean): Promise<{ share: Share }> {
  const payload: { path: string; include_subdirs?: boolean } = { path }
  if (includeSubdirs !== undefined) {
    payload.include_subdirs = includeSubdirs
  }
  return apiRequest<{ share: Share }>('/api/v1/shares', {
    method: 'POST',
    body: JSON.stringify(payload),
  })
}

export async function getShares(): Promise<{ shares: Share[] }> {
  return apiRequest<{ shares: Share[] }>('/api/v1/shares', {
    method: 'GET',
  })
}

export async function revokeShare(token: string): Promise<void> {
  const encToken = encodeURIComponent(token)
  await apiRequest<{ status: string }>(`/api/v1/shares?token=${encToken}`, {
    method: 'DELETE',
  })
}

export async function getPublicShareInfo(token: string): Promise<PublicShareInfo> {
  const encToken = encodeURIComponent(token)
  return apiRequest<PublicShareInfo>(`/api/v1/public/shares?token=${encToken}`, {
    method: 'GET',
  })
}

export async function getPublicShareFiles(token: string, subpath = '/'): Promise<PublicShareFilesResponse> {
  const encToken = encodeURIComponent(token)
  const encPath = encodeURIComponent(subpath || '/')
  return apiRequest<PublicShareFilesResponse>(`/api/v1/public/shares/files?token=${encToken}&path=${encPath}`, {
    method: 'GET',
  })
}

export function getPublicDownloadUrl(token: string, subpath?: string): string {
  const base = `/api/v1/public/shares/download?token=${encodeURIComponent(token)}`
  if (subpath && subpath !== '/') {
    return `${base}&path=${encodeURIComponent(subpath)}`
  }
  return base
}
