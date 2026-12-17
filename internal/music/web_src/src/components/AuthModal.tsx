import React, { useState } from 'react'
import { Check, Plus, ShieldCheck, Sparkles, UserCheck, X } from 'lucide-react'
import { useAuth } from '../context/AuthContext'
import { useBackOverlay } from '../utils/backStack'
import { BrandMark } from './BrandMark'

export function AuthModal() {
  const {
    authModalOpen,
    setAuthModalOpen,
    isAuthenticated,
    appInfo,
    login,
    register,
    profiles,
    activeProfile,
    selectProfile,
    createProfile,
    logout,
    loading,
  } = useAuth()

  const [mode, setMode] = useState<'login' | 'register'>('login')
  const [username, setUsername] = useState('')
  const [displayName, setDisplayName] = useState('')
  const [password, setPassword] = useState('')
  const [newProfileName, setNewProfileName] = useState('')
  const [error, setError] = useState('')

  useBackOverlay('auth-modal', authModalOpen && isAuthenticated, () => setAuthModalOpen(false), 35)

  if (!authModalOpen) return null

  const submitAuth = async (e: React.FormEvent) => {
    e.preventDefault()
    setError('')
    try {
      if (mode === 'login') {
        await login(username.trim(), password)
      } else {
        await register(username.trim(), displayName.trim(), password)
      }
    } catch (err: unknown) {
      setError(err instanceof Error ? err.message : 'Authentication failed')
    }
  }

  const fillDemo = () => {
    setMode('login')
    setUsername('demo')
    setPassword('aurora123')
    setError('')
  }

  const submitProfile = async (e: React.FormEvent) => {
    e.preventDefault()
    if (!newProfileName.trim()) return
    setError('')
    try {
      await createProfile(newProfileName.trim())
      setNewProfileName('')
    } catch (err: unknown) {
      setError(err instanceof Error ? err.message : 'Profile creation failed')
    }
  }

  return (
    <div
      style={{
        position: 'fixed',
        inset: 0,
        zIndex: 90,
        background: 'rgba(5, 6, 9, 0.72)',
        backdropFilter: 'blur(14px)',
        display: 'flex',
        alignItems: 'center',
        justifyContent: 'center',
        padding: 16,
      }}
      onClick={() => isAuthenticated && setAuthModalOpen(false)}
    >
      <div
        className="glass-strong"
        style={{
          width: '100%',
          maxWidth: 420,
          maxHeight: '90vh',
          overflowY: 'auto',
          borderRadius: 22,
          padding: 20,
          boxShadow: 'var(--shadow)',
          borderColor: 'var(--border-gold)',
        }}
        onClick={(e) => e.stopPropagation()}
      >
        <div style={{ display: 'flex', alignItems: 'center', justifyContent: 'space-between', marginBottom: 16 }}>
          <div style={{ display: 'flex', alignItems: 'center', gap: 10 }}>
            <BrandMark size={36} />
            <div>
              <div style={{ fontWeight: 700, fontSize: 17 }}>
                {isAuthenticated ? 'AuroraPlay Profiles' : 'AuroraPlay Single Sign-In'}
              </div>
              <div style={{ fontSize: 12, color: 'var(--muted)' }}>
                {isAuthenticated
                  ? 'Isolated likes, mixes & radio per profile'
                  : 'One account across Movies, Live TV & Aurora Music'}
              </div>
            </div>
          </div>
          {isAuthenticated && (
            <button
              className="btn-glass"
              style={{ width: 40, height: 40, padding: 0, flexShrink: 0 }}
              onClick={() => setAuthModalOpen(false)}
              aria-label="Close"
            >
              <X size={18} />
            </button>
          )}
        </div>

        {error && (
          <div
            style={{
              background: 'rgba(248, 113, 113, 0.14)',
              border: '1px solid rgba(248, 113, 113, 0.45)',
              color: 'var(--danger)',
              padding: '9px 12px',
              borderRadius: 12,
              fontSize: 13,
              marginBottom: 12,
            }}
          >
            {error}
          </div>
        )}

        {isAuthenticated ? (
          <div style={{ display: 'flex', flexDirection: 'column', gap: 12 }}>
            <div style={{ display: 'flex', flexDirection: 'column', gap: 8 }}>
              {profiles.map((p) => {
                const active = activeProfile?.id === p.id
                return (
                  <button
                    key={p.id}
                    className="btn-glass"
                    style={{
                      minHeight: 46,
                      justifyContent: 'space-between',
                      padding: '11px 14px',
                      borderRadius: 14,
                      borderColor: active ? 'var(--gold)' : 'var(--border)',
                      background: active ? 'rgba(212,175,55,0.14)' : 'var(--glass)',
                    }}
                    onClick={() => {
                      selectProfile(p.id)
                      setAuthModalOpen(false)
                    }}
                  >
                    <span style={{ display: 'flex', alignItems: 'center', gap: 10 }}>
                      <UserCheck size={16} color={active ? 'var(--gold)' : 'var(--muted)'} />
                      <span>{p.name}</span>
                      {p.is_default && (
                        <span style={{ fontSize: 11, color: 'var(--muted)' }}>(Main)</span>
                      )}
                    </span>
                    {active && <Check size={16} color="var(--gold)" />}
                  </button>
                )
              })}
            </div>

            <form onSubmit={submitProfile} style={{ display: 'flex', gap: 8, marginTop: 4 }}>
              <input
                type="text"
                placeholder="New profile name (e.g. Workout)"
                value={newProfileName}
                onChange={(e) => setNewProfileName(e.target.value)}
                style={{
                  flex: 1,
                  minHeight: 44,
                  padding: '10px 12px',
                  borderRadius: 12,
                  border: '1px solid var(--border)',
                  background: 'var(--glass)',
                  color: 'var(--text)',
                  fontSize: 13.5,
                }}
              />
              <button type="submit" className="btn-gold" style={{ minHeight: 44, padding: '10px 16px', fontSize: 13 }}>
                <Plus size={15} /> Add
              </button>
            </form>

            <div style={{ display: 'flex', justifyContent: 'space-between', alignItems: 'center', paddingTop: 10, borderTop: '1px solid var(--border-soft)' }}>
              <span style={{ fontSize: 12, color: 'var(--muted)', display: 'flex', alignItems: 'center', gap: 6 }}>
                <ShieldCheck size={14} color="var(--emerald)" /> Unified AuroraPlay Token
              </span>
              <button className="btn-glass" style={{ minHeight: 40, padding: '8px 16px', fontSize: 13, color: 'var(--danger)' }} onClick={logout}>
                Sign Out
              </button>
            </div>
          </div>
        ) : (
          <form onSubmit={submitAuth} style={{ display: 'flex', flexDirection: 'column', gap: 11 }}>
            <div style={{ display: 'flex', gap: 6, marginBottom: 4 }}>
              <button
                type="button"
                className={mode === 'login' ? 'btn-gold' : 'btn-glass'}
                style={{ flex: 1, padding: '8px 10px', fontSize: 13 }}
                onClick={() => setMode('login')}
              >
                Sign In
              </button>
              <button
                type="button"
                className={mode === 'register' ? 'btn-gold' : 'btn-glass'}
                style={{ flex: 1, padding: '8px 10px', fontSize: 13 }}
                onClick={() => setMode('register')}
              >
                Create Account
              </button>
            </div>

            <input
              type="text"
              required
              placeholder="Username"
              value={username}
              onChange={(e) => setUsername(e.target.value)}
              style={{
                padding: '10px 13px',
                borderRadius: 12,
                border: '1px solid var(--border)',
                background: 'var(--glass)',
                color: 'var(--text)',
                fontSize: 14,
              }}
            />

            {mode === 'register' && (
              <input
                type="text"
                placeholder="Display Name (optional)"
                value={displayName}
                onChange={(e) => setDisplayName(e.target.value)}
                style={{
                  padding: '10px 13px',
                  borderRadius: 12,
                  border: '1px solid var(--border)',
                  background: 'var(--glass)',
                  color: 'var(--text)',
                  fontSize: 14,
                }}
              />
            )}

            <input
              type="password"
              required
              placeholder="Password"
              value={password}
              onChange={(e) => setPassword(e.target.value)}
              style={{
                padding: '10px 13px',
                borderRadius: 12,
                border: '1px solid var(--border)',
                background: 'var(--glass)',
                color: 'var(--text)',
                fontSize: 14,
              }}
            />

            <button type="submit" disabled={loading} className="btn-gold" style={{ padding: '11px 16px', fontSize: 14, marginTop: 4 }}>
              {loading ? 'Signing in...' : mode === 'login' ? 'Enter Aurora Music' : 'Create & Enter'}
            </button>

            {appInfo?.sandbox_mode && appInfo?.demo_hint && (
              <button
                type="button"
                className="btn-glass"
                style={{
                  padding: '9px 12px',
                  fontSize: 12,
                  justifyContent: 'center',
                  marginTop: 2,
                  borderColor: 'var(--border-gold)',
                  background: 'rgba(212,175,55,0.10)',
                  color: 'var(--gold-bright)',
                }}
                onClick={fillDemo}
              >
                <Sparkles size={14} color="var(--gold)" /> Fill Sandbox Account ({appInfo.demo_hint})
              </button>
            )}
          </form>
        )}
      </div>
    </div>
  )
}
