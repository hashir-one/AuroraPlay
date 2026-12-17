import { useEffect, useMemo, useState } from 'react'
import { Check, Languages, Search, Sparkles, X } from 'lucide-react'
import { useAuth } from '../context/AuthContext'
import { usePlayer } from '../context/PlayerContext'
import type { OnboardingArtistOption } from '../types'
import { musicApi } from '../utils/api'
import { useBackOverlay } from '../utils/backStack'

const DEFAULT_LANGUAGES = ['Hindi', 'Malayalam', 'Tamil', 'English', 'Telugu', 'Punjabi', 'Kannada', 'Korean']

export function TasteOnboardingModal() {
  const { isAuthenticated, activeProfile } = useAuth()
  const { onboardingOpen, setOnboardingOpen, notifyTasteUpdated, showToast } = usePlayer()

  const [step, setStep] = useState<'languages' | 'artists'>('languages')
  const [availableLanguages, setAvailableLanguages] = useState<string[]>(DEFAULT_LANGUAGES)
  const [selectedLangs, setSelectedLangs] = useState<string[]>(['Hindi', 'Malayalam'])
  const [artistQuery, setArtistQuery] = useState('')
  const [artists, setArtists] = useState<OnboardingArtistOption[]>([])
  const [selectedArtists, setSelectedArtists] = useState<Record<string, OnboardingArtistOption>>({})
  const [loading, setLoading] = useState(false)
  const [saving, setSaving] = useState(false)

  useBackOverlay('onboarding-modal', onboardingOpen && isAuthenticated, () => setOnboardingOpen(false), 35)

  // Load existing saved onboarding prefs when modal opens
  useEffect(() => {
    if (!onboardingOpen || !isAuthenticated) return
    setStep('languages')
    setArtistQuery('')
    void musicApi
      .getOnboarding()
      .then((st) => {
        if (st.languages && st.languages.length > 0) {
          setSelectedLangs(st.languages)
        }
        if (st.artists && st.artists.length > 0) {
          const map: Record<string, OnboardingArtistOption> = {}
          for (const a of st.artists) {
            if (a.id) map[a.id] = a
          }
          setSelectedArtists(map)
        } else {
          setSelectedArtists({})
        }
      })
      .catch(() => {})
  }, [onboardingOpen, isAuthenticated, activeProfile?.id])

  const selectedIds = useMemo(() => Object.keys(selectedArtists), [selectedArtists])
  const selectedIdsKey = selectedIds.slice(0, 3).join(',')

  // Load artists catalog dynamically filtered by language, search text, and selected artists for Similar-Artist expansion
  useEffect(() => {
    if (!onboardingOpen || !isAuthenticated || step !== 'artists') return
    let cancelled = false
    setLoading(true)
    const timer = window.setTimeout(() => {
      void musicApi
        .onboardingCatalog({
          langs: selectedLangs.map((l) => l.toLowerCase()),
          q: artistQuery.trim(),
          seedArtistIds: selectedIds.slice(0, 3),
        })
        .then((res) => {
          if (cancelled) return
          if (res.languages?.length) setAvailableLanguages(res.languages)
          setArtists(res.artists || [])
        })
        .catch(() => {})
        .finally(() => {
          if (!cancelled) setLoading(false)
        })
    }, artistQuery.trim() ? 220 : 20)

    return () => {
      cancelled = true
      window.clearTimeout(timer)
    }
  }, [onboardingOpen, isAuthenticated, step, selectedLangs, artistQuery, selectedIdsKey])

  useEffect(() => {
    if (!onboardingOpen) return
    const onKey = (e: KeyboardEvent) => {
      if (e.key === 'Escape') setOnboardingOpen(false)
    }
    window.addEventListener('keydown', onKey)
    return () => window.removeEventListener('keydown', onKey)
  }, [onboardingOpen, setOnboardingOpen])

  if (!onboardingOpen || !isAuthenticated) return null

  const toggleLanguage = (lang: string) => {
    setSelectedLangs((prev) =>
      prev.includes(lang) ? (prev.length > 1 ? prev.filter((x) => x !== lang) : prev) : [...prev, lang]
    )
  }

  const toggleArtist = (ar: OnboardingArtistOption) => {
    setSelectedArtists((prev) => {
      const next = { ...prev }
      if (next[ar.id]) {
        delete next[ar.id]
      } else {
        next[ar.id] = ar
      }
      return next
    })
  }

  const handleSave = async (skipped = false) => {
    setSaving(true)
    try {
      await musicApi.saveOnboarding({
        skipped,
        languages: selectedLangs,
        artists: skipped ? [] : Object.values(selectedArtists),
      })
      notifyTasteUpdated()
      setOnboardingOpen(false)
      showToast(
        skipped
          ? 'Skipped taste setup — open Tune Taste anytime'
          : `Saved ${Object.keys(selectedArtists).length} favorite artists & built your Mixes`
      )
    } catch (err: unknown) {
      showToast(err instanceof Error ? err.message : 'Failed to save taste profile')
    } finally {
      setSaving(false)
    }
  }

  const selectedCount = selectedIds.length
  const similarSuggestions = artists.filter((a) => Boolean(a.reason))
  const mainArtists = artists.filter((a) => !a.reason)

  return (
    <div
      style={{
        position: 'fixed',
        inset: 0,
        zIndex: 110,
        background: 'rgba(6,8,14,0.78)',
        backdropFilter: 'blur(16px)',
        display: 'flex',
        alignItems: 'center',
        justifyContent: 'center',
        padding: 16,
      }}
      role="dialog"
      aria-modal="true"
      aria-label="Personalize Aurora Music Taste"
    >
      <div
        className="glass-strong"
        style={{
          width: 'min(720px, 100%)',
          maxHeight: 'min(88vh, 760px)',
          borderRadius: 24,
          borderColor: 'var(--border-gold)',
          display: 'flex',
          flexDirection: 'column',
          overflow: 'hidden',
          boxShadow: '0 24px 60px rgba(0,0,0,0.45)',
        }}
      >
        {/* Modal Header */}
        <div
          style={{
            padding: '18px 22px 14px 22px',
            borderBottom: '1px solid var(--border)',
            display: 'flex',
            alignItems: 'flex-start',
            justifyContent: 'space-between',
            gap: 12,
          }}
        >
          <div>
            <div style={{ display: 'inline-flex', alignItems: 'center', gap: 6, fontSize: 11.5, fontWeight: 700, color: 'var(--gold-bright)', letterSpacing: '0.04em' }}>
              <Sparkles size={14} /> PERSONALIZE YOUR TASTE
            </div>
            <h2 style={{ margin: '4px 0 2px 0', fontSize: 20, fontWeight: 800 }}>
              {step === 'languages' ? 'What music languages do you love?' : 'Choose 3 or more artists you like'}
            </h2>
            <div style={{ fontSize: 13, color: 'var(--muted)' }}>
              {step === 'languages'
                ? 'We use this to personalize Daily Mixes and Taste Radio from your very first track.'
                : 'Pick at least 3 favorites — similar artists unlock below automatically as you choose.'}
            </div>
          </div>

          <button
            type="button"
            className="btn-glass"
            style={{ padding: 7 }}
            aria-label="Close taste setup"
            onClick={() => void handleSave(true)}
          >
            <X size={16} />
          </button>
        </div>

        {/* Modal Body */}
        <div style={{ flex: 1, overflowY: 'auto', padding: '18px 22px', display: 'flex', flexDirection: 'column', gap: 18 }}>
          {step === 'languages' ? (
            <div style={{ display: 'grid', gridTemplateColumns: 'repeat(auto-fill, minmax(145px, 1fr))', gap: 10 }}>
              {availableLanguages.map((lang) => {
                const active = selectedLangs.some((l) => l.toLowerCase() === lang.toLowerCase())
                return (
                  <button
                    key={lang}
                    type="button"
                    className={active ? 'btn-gold' : 'btn-glass'}
                    style={{
                      minHeight: 54,
                      borderRadius: 14,
                      padding: '12px 14px',
                      fontSize: 14,
                      fontWeight: 700,
                      justifyContent: 'space-between',
                    }}
                    onClick={() => toggleLanguage(lang)}
                  >
                    <span style={{ display: 'flex', alignItems: 'center', gap: 8 }}>
                      <Languages size={15} /> {lang}
                    </span>
                    {active && <Check size={16} />}
                  </button>
                )
              })}
            </div>
          ) : (
            <>
              <div style={{ position: 'relative' }}>
                <Search size={16} style={{ position: 'absolute', left: 13, top: '50%', transform: 'translateY(-50%)', color: 'var(--muted)' }} />
                <input
                  type="search"
                  value={artistQuery}
                  onChange={(e) => setArtistQuery(e.target.value)}
                  placeholder="Search any artist (Arijit, Sushin Shyam, Anirudh, Weeknd...)"
                  style={{
                    width: '100%',
                    padding: '10px 14px 10px 38px',
                    borderRadius: 9999,
                    border: '1px solid var(--border-gold)',
                    background: 'var(--glass)',
                    color: 'var(--text)',
                    fontSize: 13.5,
                  }}
                />
              </div>

              {similarSuggestions.length > 0 && (
                <div>
                  <div style={{ fontSize: 12, fontWeight: 700, color: 'var(--gold-bright)', marginBottom: 8 }}>
                    MORE ARTISTS BASED ON YOUR PICKS
                  </div>
                  <div style={{ display: 'grid', gridTemplateColumns: 'repeat(auto-fill, minmax(112px, 1fr))', gap: 10 }}>
                    {similarSuggestions.slice(0, 8).map((ar) => {
                      const picked = Boolean(selectedArtists[ar.id])
                      return (
                        <button
                          key={`sim-${ar.id}`}
                          type="button"
                          onClick={() => toggleArtist(ar)}
                          className="glass-panel"
                          style={{
                            padding: '10px 8px',
                            borderRadius: 14,
                            display: 'flex',
                            flexDirection: 'column',
                            alignItems: 'center',
                            gap: 6,
                            cursor: 'pointer',
                            borderColor: picked ? 'var(--gold-bright)' : 'var(--border)',
                            background: picked ? 'rgba(212,175,55,0.18)' : 'var(--glass)',
                          }}
                        >
                          <div style={{ position: 'relative', width: 62, height: 62 }}>
                            {ar.image_url ? (
                              <img
                                src={ar.image_url}
                                alt={ar.name}
                                style={{ width: 62, height: 62, borderRadius: '9999px', objectFit: 'cover' }}
                              />
                            ) : (
                              <div style={{ width: 62, height: 62, borderRadius: '9999px', background: 'rgba(212,175,55,0.2)', display: 'flex', alignItems: 'center', justifyContent: 'center', fontWeight: 800 }}>
                                {ar.name.slice(0, 1)}
                              </div>
                            )}
                            {picked && (
                              <span style={{ position: 'absolute', right: -2, bottom: -2, width: 22, height: 22, borderRadius: '9999px', background: 'var(--gold-bright)', color: '#111', display: 'flex', alignItems: 'center', justifyContent: 'center' }}>
                                <Check size={13} strokeWidth={3} />
                              </span>
                            )}
                          </div>
                          <div className="clamp-1" style={{ fontSize: 12, fontWeight: 700, width: '100%', textAlign: 'center' }}>
                            {ar.name}
                          </div>
                          <div className="clamp-1" style={{ fontSize: 10.5, color: 'var(--gold)', width: '100%', textAlign: 'center' }}>
                            {ar.reason}
                          </div>
                        </button>
                      )
                    })}
                  </div>
                </div>
              )}

              <div>
                <div style={{ display: 'flex', alignItems: 'center', justifyContent: 'space-between', marginBottom: 8 }}>
                  <span style={{ fontSize: 12, fontWeight: 700, color: 'var(--muted)' }}>
                    {artistQuery.trim() ? 'ARTIST RESULTS' : `RECOMMENDED FOR ${selectedLangs.join(' · ').toUpperCase()}`}
                  </span>
                  {loading && <span style={{ fontSize: 11.5, color: 'var(--gold-bright)' }}>Loading...</span>}
                </div>
                <div style={{ display: 'grid', gridTemplateColumns: 'repeat(auto-fill, minmax(112px, 1fr))', gap: 10 }}>
                  {mainArtists.map((ar) => {
                    const picked = Boolean(selectedArtists[ar.id])
                    return (
                      <button
                        key={ar.id}
                        type="button"
                        onClick={() => toggleArtist(ar)}
                        className="glass-panel"
                        style={{
                          padding: '10px 8px',
                          borderRadius: 14,
                          display: 'flex',
                          flexDirection: 'column',
                          alignItems: 'center',
                          gap: 6,
                          cursor: 'pointer',
                          borderColor: picked ? 'var(--gold-bright)' : 'var(--border)',
                          background: picked ? 'rgba(212,175,55,0.18)' : 'var(--glass)',
                        }}
                      >
                        <div style={{ position: 'relative', width: 66, height: 66 }}>
                          {ar.image_url ? (
                            <img
                              src={ar.image_url}
                              alt={ar.name}
                              style={{ width: 66, height: 66, borderRadius: '9999px', objectFit: 'cover' }}
                            />
                          ) : (
                            <div style={{ width: 66, height: 66, borderRadius: '9999px', background: 'rgba(212,175,55,0.2)', display: 'flex', alignItems: 'center', justifyContent: 'center', fontWeight: 800 }}>
                              {ar.name.slice(0, 1)}
                            </div>
                          )}
                          {picked && (
                            <span style={{ position: 'absolute', right: -2, bottom: -2, width: 22, height: 22, borderRadius: '9999px', background: 'var(--gold-bright)', color: '#111', display: 'flex', alignItems: 'center', justifyContent: 'center' }}>
                              <Check size={13} strokeWidth={3} />
                            </span>
                          )}
                        </div>
                        <div className="clamp-1" style={{ fontSize: 12.5, fontWeight: 700, width: '100%', textAlign: 'center' }}>
                          {ar.name}
                        </div>
                        {ar.subtitle && (
                          <div className="clamp-1" style={{ fontSize: 10.5, color: 'var(--muted)', width: '100%', textAlign: 'center' }}>
                            {ar.subtitle}
                          </div>
                        )}
                      </button>
                    )
                  })}
                </div>
              </div>
            </>
          )}
        </div>

        {/* Footer */}
        <div
          style={{
            padding: '14px 22px',
            borderTop: '1px solid var(--border)',
            display: 'flex',
            alignItems: 'center',
            justifyContent: 'space-between',
            flexWrap: 'wrap',
            gap: 10,
          }}
        >
          <button type="button" className="btn-glass" style={{ fontSize: 12.5, padding: '8px 14px' }} disabled={saving} onClick={() => void handleSave(true)}>
            Skip for now
          </button>

          <div style={{ display: 'flex', alignItems: 'center', gap: 8 }}>
            {step === 'artists' && (
              <button type="button" className="btn-glass" style={{ fontSize: 13, padding: '9px 15px' }} onClick={() => setStep('languages')}>
                Back
              </button>
            )}
            {step === 'languages' ? (
              <button
                type="button"
                className="btn-gold"
                style={{ fontSize: 13.5, padding: '9px 18px' }}
                onClick={() => setStep('artists')}
              >
                Next: Pick Artists ({selectedLangs.length})
              </button>
            ) : (
              <button
                type="button"
                className="btn-gold"
                style={{ fontSize: 13.5, padding: '9px 18px', opacity: selectedCount < 3 || saving ? 0.65 : 1 }}
                disabled={selectedCount < 3 || saving}
                onClick={() => void handleSave(false)}
              >
                {saving
                  ? 'Building Mixes...'
                  : selectedCount < 3
                    ? `Pick ${3 - selectedCount} more artist${3 - selectedCount === 1 ? '' : 's'}`
                    : `Finish & Build Mixes (${selectedCount})`}
              </button>
            )}
          </div>
        </div>
      </div>
    </div>
  )
}
