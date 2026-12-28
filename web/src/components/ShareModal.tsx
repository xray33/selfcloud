import React, { useState, useEffect, useRef } from 'react'
import { Share2, Copy, Check, X, Trash2, FolderTree, Folder } from 'lucide-react'
import { NodeItem, Share } from '../types'
import { createShare, revokeShare } from '../api/shares'

interface ShareModalProps {
  item: NodeItem | null
  existingShare?: Share | null
  onClose: () => void
  onShareChanged?: () => void
}

export const ShareModal: React.FC<ShareModalProps> = ({
  item,
  existingShare,
  onClose,
  onShareChanged,
}) => {
  const [share, setShare] = useState<Share | null>(null)
  const [includeSubdirs, setIncludeSubdirs] = useState(true)
  const [loading, setLoading] = useState(false)
  const [revoking, setRevoking] = useState(false)
  const [error, setError] = useState('')
  const [copied, setCopied] = useState(false)
  const initializedPathRef = useRef<string | null>(null)

  useEffect(() => {
    if (!item) {
      initializedPathRef.current = null
      return
    }
    if (initializedPathRef.current === item.path) {
      return
    }
    initializedPathRef.current = item.path

    setError('')
    setCopied(false)
    setIncludeSubdirs(true)

    if (existingShare) {
      setShare(existingShare)
      setLoading(false)
      return
    }

    setShare(null)

    // Preserve instant link creation for files; directories pause so user can pick "With subdirectories".
    if (!item.is_dir) {
      setLoading(true)
      createShare(item.path)
        .then((res) => {
          setShare(res.share)
          onShareChanged?.()
        })
        .catch((err) => setError(err.message || 'Failed to create share link'))
        .finally(() => setLoading(false))
    }
  }, [item, existingShare, onShareChanged])

  if (!item) return null

  const fullShareUrl = share ? `${window.location.origin}/s/${share.token}` : ''

  const handleCreateShare = async () => {
    setLoading(true)
    setError('')
    try {
      const res = await createShare(item.path, item.is_dir ? includeSubdirs : undefined)
      setShare(res.share)
      onShareChanged?.()
    } catch (err: any) {
      setError(err.message || 'Failed to create share link')
    } finally {
      setLoading(false)
    }
  }

  const handleRevoke = async () => {
    if (!share) return
    setRevoking(true)
    setError('')
    try {
      await revokeShare(share.token)
      setShare(null)
      setCopied(false)
      onShareChanged?.()
    } catch (err: any) {
      setError(err.message || 'Failed to stop sharing')
    } finally {
      setRevoking(false)
    }
  }

  const handleCopy = () => {
    if (fullShareUrl) {
      navigator.clipboard.writeText(fullShareUrl)
      setCopied(true)
      setTimeout(() => setCopied(false), 2000)
    }
  }

  return (
    <div className="fixed inset-0 z-50 flex items-center justify-center p-4 bg-slate-950/80 backdrop-blur-sm">
      <div className="bg-slate-900 border border-slate-800 rounded-2xl w-full max-w-md p-6 shadow-2xl">
        <div className="flex items-center justify-between pb-4 border-b border-slate-800">
          <div className="flex items-center space-x-2 text-slate-100 font-semibold">
            <Share2 className="w-5 h-5 text-purple-400" />
            <span>{item.is_dir ? 'Share Folder' : 'Share Link'}</span>
          </div>
          <button onClick={onClose} className="text-slate-400 hover:text-slate-200">
            <X className="w-5 h-5" />
          </button>
        </div>

        <div className="mt-4 space-y-4">
          <p className="text-xs text-slate-400">
            Anyone with this link will have read-only access to{' '}
            <span className="font-semibold text-slate-200">{item.name}</span> without logging in.
          </p>

          {loading && (
            <div className="py-6 text-center text-sm text-slate-500 animate-pulse">
              Generating public link...
            </div>
          )}

          {error && (
            <div className="p-3 bg-red-500/10 border border-red-500/20 text-red-400 text-xs rounded-xl">
              {error}
            </div>
          )}

          {/* Share Creation Form (directories, or files after revoking) */}
          {!loading && !share && (
            <div className="space-y-4">
              {item.is_dir && (
                <label className="flex items-start space-x-3 p-3.5 bg-slate-950/80 border border-slate-800 rounded-xl cursor-pointer hover:border-slate-700 transition-colors">
                  <input
                    type="checkbox"
                    checked={includeSubdirs}
                    onChange={(e) => setIncludeSubdirs(e.target.checked)}
                    className="mt-0.5 rounded border-slate-700 bg-slate-800 text-purple-500 focus:ring-purple-500/30"
                  />
                  <div className="flex-1">
                    <div className="text-sm font-medium text-slate-200">With subdirectories</div>
                    <div className="text-xs text-slate-400 mt-0.5">
                      {includeSubdirs
                        ? 'Visitors can browse and download nested subfolders inside this directory.'
                        : 'Only files directly inside this directory will be visible and downloadable.'}
                    </div>
                  </div>
                </label>
              )}

              <button
                onClick={handleCreateShare}
                className="w-full flex items-center justify-center space-x-2 py-2.5 px-4 bg-purple-600 hover:bg-purple-500 text-white text-sm font-semibold rounded-xl shadow-lg shadow-purple-600/20 transition-all"
              >
                <Share2 className="w-4 h-4" />
                <span>Create Share Link</span>
              </button>
            </div>
          )}

          {/* Active Share Display */}
          {share && (
            <div className="space-y-3">
              {share.is_dir && (
                <div className="flex items-center space-x-2 text-xs">
                  {share.include_subdirs ? (
                    <span className="inline-flex items-center space-x-1.5 px-2.5 py-1 bg-emerald-500/10 text-emerald-400 border border-emerald-500/20 rounded-lg font-medium">
                      <FolderTree className="w-3.5 h-3.5" />
                      <span>With subdirectories</span>
                    </span>
                  ) : (
                    <span className="inline-flex items-center space-x-1.5 px-2.5 py-1 bg-slate-800 text-slate-300 border border-slate-700 rounded-lg font-medium">
                      <Folder className="w-3.5 h-3.5" />
                      <span>Files only (no subdirectories)</span>
                    </span>
                  )}
                </div>
              )}

              <div className="space-y-1.5">
                <label className="block text-xs font-medium text-slate-400">Public Share URL</label>
                <div className="flex items-center space-x-2">
                  <input
                    type="text"
                    readOnly
                    value={fullShareUrl}
                    className="flex-1 px-3 py-2 bg-slate-950 border border-slate-800 rounded-xl text-xs font-mono text-purple-300 focus:outline-none"
                  />
                  <button
                    onClick={handleCopy}
                    className="flex items-center space-x-1 px-3.5 py-2 bg-purple-600 hover:bg-purple-500 text-white text-xs font-medium rounded-xl transition-all shadow-lg shadow-purple-600/20 shrink-0"
                  >
                    {copied ? <Check className="w-4 h-4" /> : <Copy className="w-4 h-4" />}
                    <span>{copied ? 'Copied!' : 'Copy'}</span>
                  </button>
                </div>
              </div>
            </div>
          )}

          <div className="flex items-center justify-between pt-2">
            <div>
              {share && (
                <button
                  onClick={handleRevoke}
                  disabled={revoking}
                  className="inline-flex items-center space-x-1.5 px-3 py-2 text-xs font-medium text-red-400 hover:bg-red-500/10 rounded-xl border border-red-500/20 transition-colors disabled:opacity-50"
                >
                  <Trash2 className="w-3.5 h-3.5" />
                  <span>{revoking ? 'Stopping...' : 'Stop Sharing'}</span>
                </button>
              )}
            </div>
            <button
              onClick={onClose}
              className="px-4 py-2 bg-slate-800 hover:bg-slate-700 text-slate-300 text-sm font-medium rounded-xl transition-colors"
            >
              Done
            </button>
          </div>
        </div>
      </div>
    </div>
  )
}
