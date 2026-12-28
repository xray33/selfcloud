import React, { useState, useEffect, useCallback } from 'react'
import { Cloud, Download, FileArchive, Folder, Lock, Search } from 'lucide-react'
import { PublicShareInfo, PublicShareItem } from '../types'
import { getPublicShareInfo, getPublicShareFiles, getPublicDownloadUrl } from '../api/shares'
import { FileIcon } from '../components/FileIcon'
import { Breadcrumb } from '../components/Breadcrumb'
import { PublicFileList } from '../components/PublicFileList'

interface PublicSharePageProps {
  token: string
}

function formatBytes(bytes: number): string {
  if (bytes === 0) return '-'
  const k = 1024
  const sizes = ['B', 'KB', 'MB', 'GB', 'TB']
  const i = Math.floor(Math.log(bytes) / Math.log(k))
  return `${parseFloat((bytes / Math.pow(k, i)).toFixed(1))} ${sizes[i]}`
}

function getInitialSubpath(): string {
  const params = new URLSearchParams(window.location.search)
  return params.get('path') || '/'
}

export const PublicSharePage: React.FC<PublicSharePageProps> = ({ token }) => {
  const [info, setInfo] = useState<PublicShareInfo | null>(null)
  const [currentPath, setCurrentPath] = useState<string>(getInitialSubpath)
  const [items, setItems] = useState<PublicShareItem[]>([])
  const [searchQuery, setSearchQuery] = useState('')
  const [loading, setLoading] = useState(true)
  const [loadingDir, setLoadingDir] = useState(false)
  const [error, setError] = useState('')
  const [dirError, setDirError] = useState('')

  useEffect(() => {
    setLoading(true)
    setError('')
    getPublicShareInfo(token)
      .then((res) => setInfo(res))
      .catch((err) => setError(err.message || 'Share link not found or expired'))
      .finally(() => setLoading(false))
  }, [token])

  const loadSharedDirectory = useCallback(
    async (subpath: string) => {
      setLoadingDir(true)
      setDirError('')
      try {
        const res = await getPublicShareFiles(token, subpath)
        setItems(res.items || [])
      } catch (err: any) {
        setDirError(err.message || 'Failed to load shared folder contents')
        setItems([])
      } finally {
        setLoadingDir(false)
      }
    },
    [token]
  )

  useEffect(() => {
    if (info?.is_dir) {
      loadSharedDirectory(currentPath)
    }
  }, [info, currentPath, loadSharedDirectory])

  useEffect(() => {
    const handlePopState = () => {
      const p = new URLSearchParams(window.location.search).get('path') || '/'
      setCurrentPath(p)
      setSearchQuery('')
    }
    window.addEventListener('popstate', handlePopState)
    return () => window.removeEventListener('popstate', handlePopState)
  }, [])

  const handleNavigate = (subpath: string) => {
    setCurrentPath(subpath)
    setSearchQuery('')
    const newUrl =
      subpath === '/'
        ? window.location.pathname
        : `${window.location.pathname}?path=${encodeURIComponent(subpath)}`
    window.history.pushState({ path: subpath }, '', newUrl)
  }

  const handleDownloadFile = () => {
    window.open(getPublicDownloadUrl(token), '_blank')
  }

  const handleDownloadItem = (item: PublicShareItem) => {
    window.open(getPublicDownloadUrl(token, item.path), '_blank')
  }

  const handleDownloadCurrentZip = () => {
    window.open(getPublicDownloadUrl(token, currentPath), '_blank')
  }

  // Read-only Directory Explorer view
  if (info?.is_dir) {
    const filteredItems = items.filter((item) =>
      item.name.toLowerCase().includes(searchQuery.toLowerCase())
    )

    return (
      <div className="min-h-screen flex flex-col bg-slate-950 text-slate-100">
        {/* Public Read-Only Header */}
        <header className="sticky top-0 z-30 bg-slate-900/80 backdrop-blur-md border-b border-slate-800">
          <div className="max-w-7xl mx-auto px-4 sm:px-6 lg:px-8 h-16 flex items-center justify-between gap-4">
            <div className="flex items-center space-x-3 min-w-0">
              <div className="p-2 bg-purple-600/20 text-purple-400 rounded-xl border border-purple-500/30 shrink-0">
                <Cloud className="w-6 h-6" />
              </div>
              <div className="min-w-0">
                <div className="flex items-center space-x-2">
                  <span className="text-base sm:text-lg font-bold text-white tracking-tight truncate">
                    {info.name}
                  </span>
                  <span className="inline-flex items-center space-x-1 px-2 py-0.5 bg-purple-500/10 text-purple-300 text-[11px] font-semibold rounded-full border border-purple-500/20 shrink-0">
                    <Lock className="w-3 h-3" />
                    <span>Read-only</span>
                  </span>
                </div>
                <p className="text-xs text-slate-400 hidden sm:block">Shared folder via SelfCloud</p>
              </div>
            </div>

            <button
              onClick={handleDownloadCurrentZip}
              className="flex items-center space-x-2 px-4 py-2 bg-purple-600 hover:bg-purple-500 text-white font-semibold text-sm rounded-xl shadow-lg shadow-purple-600/20 transition-all shrink-0"
              title="Download current folder as ZIP archive"
            >
              <FileArchive className="w-4 h-4" />
              <span className="hidden sm:inline">Download ZIP</span>
            </button>
          </div>
        </header>

        <main className="flex-1 max-w-7xl w-full mx-auto px-4 sm:px-6 lg:px-8 py-6">
          {info.include_subdirs && (
            <div className="mb-2">
              <Breadcrumb
                currentPath={currentPath}
                onNavigate={handleNavigate}
                rootLabel={info.name}
                rootIcon={<Folder className="w-4 h-4" />}
              />
            </div>
          )}

          {/* Read-only Search Toolbar */}
          <div className="flex flex-col sm:flex-row items-stretch sm:items-center justify-between gap-3 mb-6">
            <div className="relative flex-1 max-w-md">
              <Search className="w-4 h-4 absolute left-3 top-1/2 -translate-y-1/2 text-slate-500" />
              <input
                type="text"
                value={searchQuery}
                onChange={(e) => setSearchQuery(e.target.value)}
                placeholder={info.include_subdirs ? 'Filter files and folders...' : 'Filter files...'}
                className="w-full pl-9 pr-4 py-2 bg-slate-900/90 border border-slate-800 rounded-xl text-sm text-slate-200 placeholder-slate-500 focus:outline-none focus:border-purple-500 focus:ring-1 focus:ring-purple-500 transition-all"
              />
            </div>

            <div className="text-xs text-slate-500 self-end sm:self-center">
              {filteredItems.length} {filteredItems.length === 1 ? 'item' : 'items'}
            </div>
          </div>

          {dirError && (
            <div className="mb-4 p-4 bg-red-500/10 border border-red-500/20 text-red-400 text-sm rounded-2xl flex items-center justify-between gap-4">
              <span>{dirError}</span>
              {currentPath !== '/' && (
                <button
                  onClick={() => handleNavigate('/')}
                  className="px-3 py-1.5 bg-slate-800 hover:bg-slate-700 text-slate-200 text-xs font-medium rounded-lg shrink-0"
                >
                  Back to shared folder
                </button>
              )}
            </div>
          )}

          {loadingDir ? (
            <div className="py-20 text-center text-sm text-slate-500 animate-pulse">
              Loading shared folder contents...
            </div>
          ) : (
            !dirError && (
              <PublicFileList
                currentPath={currentPath}
                items={filteredItems}
                onNavigate={handleNavigate}
                onDownload={handleDownloadItem}
              />
            )
          )}
        </main>

        <footer className="py-6 text-center text-xs text-slate-600">
          Powered by SelfCloud Storage
        </footer>
      </div>
    )
  }

  // Single File Share (or Loading / Error state)
  return (
    <div className="min-h-screen flex flex-col justify-center items-center px-4 bg-slate-950 text-slate-100">
      <div className="w-full max-w-md">
        {/* Brand Header */}
        <div className="text-center mb-8">
          <div className="inline-flex p-3 bg-purple-600/20 text-purple-400 rounded-2xl border border-purple-500/30 mb-4 shadow-xl shadow-purple-600/10">
            <Cloud className="w-10 h-10" />
          </div>
          <h1 className="text-2xl font-bold text-white tracking-tight">Shared via SelfCloud</h1>
          <p className="text-sm text-slate-400 mt-1">Public file download link</p>
        </div>

        {/* Public Share Card */}
        <div className="bg-slate-900 border border-slate-800 rounded-3xl p-8 shadow-2xl">
          {loading && (
            <div className="py-12 text-center text-sm text-slate-500 animate-pulse">
              Fetching shared item details...
            </div>
          )}

          {error && (
            <div className="text-center py-6">
              <p className="text-sm text-red-400 font-medium">{error}</p>
              <p className="text-xs text-slate-500 mt-2">
                The shared item may have been unshared, moved, or deleted by its owner.
              </p>
            </div>
          )}

          {info && !info.is_dir && (
            <div className="space-y-6">
              <div className="flex items-center space-x-4 p-4 bg-slate-950/80 border border-slate-800 rounded-2xl">
                <div className="p-3 bg-slate-900 rounded-xl">
                  <FileIcon isDir={false} contentType={info.content_type} name={info.name} />
                </div>
                <div className="flex-1 truncate">
                  <h2 className="text-base font-semibold text-slate-100 truncate">{info.name}</h2>
                  <p className="text-xs text-slate-400 font-mono mt-0.5">{formatBytes(info.size)}</p>
                </div>
              </div>

              <button
                onClick={handleDownloadFile}
                className="w-full flex items-center justify-center space-x-2 py-4 px-4 bg-purple-600 hover:bg-purple-500 text-white font-semibold text-sm rounded-xl shadow-lg shadow-purple-600/25 transition-all"
              >
                <Download className="w-5 h-5" />
                <span>Download File</span>
              </button>
            </div>
          )}
        </div>

        <div className="mt-6 text-center text-xs text-slate-500">
          Powered by SelfCloud Storage
        </div>
      </div>
    </div>
  )
}
