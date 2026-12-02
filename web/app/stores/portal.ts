import { defineStore } from 'pinia'
import type { components } from '~/types/api'

type PortalMe = components['schemas']['PortalMe']

// Sessão da área do cliente. É separada da dos funcionários (outro cookie,
// outras rotas): este store só fala com /portal/*.
export const usePortalStore = defineStore('portal', () => {
  const me = ref<PortalMe | null>(null)
  const loaded = ref(false)
  const isLoggedIn = computed(() => !!me.value)
  const api = () => useNuxtApp().$api

  async function fetchMe() {
    const { data } = await api().GET('/portal/me')
    me.value = data ?? null
    loaded.value = true
    return me.value
  }

  async function login(body: { email: string, password: string }) {
    const { data, error } = await api().POST('/portal/auth/login', { body })
    if (error) throw error
    me.value = data
    loaded.value = true
    return data
  }

  async function logout() {
    await api().POST('/portal/auth/logout')
    me.value = null
    clearNuxtData()
    await navigateTo('/portal/entrar')
  }

  // A sessão caiu (401 numa chamada do portal): volta para a entrada.
  function expired() {
    me.value = null
    loaded.value = true
    navigateTo('/portal/entrar')
  }

  return { me, loaded, isLoggedIn, fetchMe, login, logout, expired }
})
