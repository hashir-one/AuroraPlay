import React, { createContext, useCallback, useContext, useEffect, useState } from 'react'
import {
  authApi,
  getStoredProfileId,
  getStoredToken,
  setStoredProfileId,
  setStoredToken,
  setUnauthorizedHandler,
} from '../utils/api'
import type { AppInfo, UserProfile } from '../types'

interface AuthContextValue {
  token: string
  userKey: string
  displayName: string
  appInfo: AppInfo | null
  profiles: UserProfile[]
  activeProfile: UserProfile | null
  theme: 'dark' | 'light'
  loading: boolean
  isAuthenticated: boolean
  authModalOpen: boolean
  setAuthModalOpen: (v: boolean) => void
  toggleTheme: () => void
  login: (username: string, password: string) => Promise<void>
  register: (username: string, displayName: string, password: string) => Promise<void>
  selectProfile: (profileId: number) => void
  createProfile: (name: string) => Promise<void>
  logout: () => void
}

const AuthContext = createContext<AuthContextValue | null>(null)

const THEME_KEY = 'aurora_music_theme'
const USER_NAME_KEY = 'aurora_music_display_name'
const USER_KEY_STORE = 'aurora_music_user_key'

export function AuthProvider({ children }: { children: React.ReactNode }) {
  const [token, setToken] = useState<string>(() => getStoredToken())
  const [userKey, setUserKey] = useState<string>(() => localStorage.getItem(USER_KEY_STORE) || '')
  const [displayName, setDisplayName] = useState<string>(() => localStorage.getItem(USER_NAME_KEY) || 'Listener')
  const [appInfo, setAppInfo] = useState<AppInfo | null>(null)
  const [profiles, setProfiles] = useState<UserProfile[]>([])
  const [activeProfileId, setActiveProfileId] = useState<number>(() => getStoredProfileId())
  const [authModalOpen, setAuthModalOpen] = useState<boolean>(false)
  const [loading, setLoading] = useState<boolean>(false)
  const [theme, setTheme] = useState<'dark' | 'light'>(() => {
    const saved = localStorage.getItem(THEME_KEY)
    return saved === 'light' ? 'light' : 'dark'
  })

  useEffect(() => {
    document.documentElement.setAttribute('data-theme', theme)
    localStorage.setItem(THEME_KEY, theme)
    const meta = document.getElementById('metaThemeColor')
    if (meta) meta.setAttribute('content', theme === 'dark' ? '#050507' : '#f4f1ea')
  }, [theme])

  const logout = useCallback(() => {
    try {
      window.dispatchEvent(new Event('aurora:before-logout'))
    } catch {}
    setStoredToken('')
    setStoredProfileId(0)
    localStorage.removeItem(USER_NAME_KEY)
    localStorage.removeItem(USER_KEY_STORE)
    setToken('')
    setUserKey('')
    setDisplayName('Listener')
    setProfiles([])
    setActiveProfileId(0)
    setAuthModalOpen(true)
  }, [])

  useEffect(() => {
    setUnauthorizedHandler(() => {
      logout()
    })
  }, [logout])

  const loadProfiles = useCallback(async (tok: string) => {
    if (!tok) {
      setProfiles([])
      return
    }
    try {
      const list = await authApi.profiles()
      setProfiles(list)
      const stored = getStoredProfileId()
      const valid = list.find((p) => p.id === stored) || list.find((p) => p.is_default) || list[0]
      if (valid) {
        setActiveProfileId(valid.id)
        setStoredProfileId(valid.id)
        if (valid.owner_user_key) {
          try {
            localStorage.setItem(USER_KEY_STORE, valid.owner_user_key)
          } catch {}
          setUserKey((cur) => cur || valid.owner_user_key)
        }
      }
    } catch {
      // Handled gracefully by unauthorized handler if 401
    }
  }, [])

  useEffect(() => {
    void authApi.info().then(setAppInfo).catch(() => {})
    if (token) {
      void loadProfiles(token)
    } else {
      setAuthModalOpen(true)
    }
  }, [token, loadProfiles])

  const login = useCallback(
    async (username: string, password: string) => {
      setLoading(true)
      try {
        const res = await authApi.login(username, password)
        setStoredToken(res.token)
        localStorage.setItem(USER_NAME_KEY, res.display_name || username)
        localStorage.setItem(USER_KEY_STORE, res.user)
        setToken(res.token)
        setUserKey(res.user)
        setDisplayName(res.display_name || username)
        setStoredProfileId(0)
        setActiveProfileId(0)
        await loadProfiles(res.token)
        setAuthModalOpen(false)
      } finally {
        setLoading(false)
      }
    },
    [loadProfiles]
  )

  const register = useCallback(
    async (username: string, name: string, password: string) => {
      setLoading(true)
      try {
        const res = await authApi.register(username, name, password)
        setStoredToken(res.token)
        localStorage.setItem(USER_NAME_KEY, res.display_name || username)
        localStorage.setItem(USER_KEY_STORE, res.user)
        setToken(res.token)
        setUserKey(res.user)
        setDisplayName(res.display_name || username)
        setStoredProfileId(0)
        setActiveProfileId(0)
        await loadProfiles(res.token)
        setAuthModalOpen(false)
      } finally {
        setLoading(false)
      }
    },
    [loadProfiles]
  )

  const selectProfile = useCallback((pid: number) => {
    try {
      window.dispatchEvent(new Event('aurora:before-profile-switch'))
    } catch {}
    setActiveProfileId(pid)
    setStoredProfileId(pid)
  }, [])

  const createProfile = useCallback(async (name: string) => {
    const res = await authApi.createProfile(name)
    if (res.profile) {
      try {
        window.dispatchEvent(new Event('aurora:before-profile-switch'))
      } catch {}
      setProfiles((prev) => [...prev, res.profile])
      setActiveProfileId(res.profile.id)
      setStoredProfileId(res.profile.id)
    }
  }, [])

  const toggleTheme = useCallback(() => {
    setTheme((t) => (t === 'dark' ? 'light' : 'dark'))
  }, [])

  const activeProfile = profiles.find((p) => p.id === activeProfileId) || profiles[0] || null

  return (
    <AuthContext.Provider
      value={{
        token,
        userKey,
        displayName,
        appInfo,
        profiles,
        activeProfile,
        theme,
        loading,
        isAuthenticated: Boolean(token),
        authModalOpen,
        setAuthModalOpen,
        toggleTheme,
        login,
        register,
        selectProfile,
        createProfile,
        logout,
      }}
    >
      {children}
    </AuthContext.Provider>
  )
}

export function useAuth() {
  const ctx = useContext(AuthContext)
  if (!ctx) throw new Error('useAuth must be used inside AuthProvider')
  return ctx
}
