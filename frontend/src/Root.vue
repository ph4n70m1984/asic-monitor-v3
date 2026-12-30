<script setup lang="ts">
import { onMounted, onBeforeUnmount, ref } from 'vue'
import { authAPI, isPWA, subscribeWebPush } from './api/client'
import App from './App.vue'
import LandingView from './views/LandingView.vue'
import LoginView from './views/LoginView.vue'

type Screen = 'loading' | 'landing' | 'login' | 'app'

// В Wails (не PWA) сразу рендерим основной App.vue без лендинга и 2FA
const screen = ref<Screen>(isPWA ? 'loading' : 'app')
const isAuthed = ref(!isPWA)
const loggingOut = ref(false)

function setRoute(nextScreen: Screen, path: string, replace = false) {
  screen.value = nextScreen
  if (!isPWA) return
  if (window.location.pathname === path) return
  if (replace) {
    window.history.replaceState({}, '', path)
  } else {
    window.history.pushState({}, '', path)
  }
}

function applyPath() {
  if (!isPWA) {
    screen.value = 'app'
    return
  }
  const path = window.location.pathname
  if (path === '/login') {
    if (isAuthed.value) {
      setRoute('app', '/app', true)
    } else {
      screen.value = 'login'
    }
    return
  }
  if (path === '/app' || path.startsWith('/app/')) {
    if (isAuthed.value) {
      screen.value = 'app'
    } else {
      setRoute('login', '/login', true)
    }
    return
  }
  // Для '/' и любых прочих путей показываем лендинг
  screen.value = 'landing'
}

async function checkSession() {
  if (!isPWA) {
    isAuthed.value = true
    screen.value = 'app'
    return
  }
  try {
    const me = await authAPI.me()
    if (me['2fa_verified']) {
      isAuthed.value = true
      subscribeWebPush().catch(() => {})
      // Если открыли '/' или '/login' уже авторизованным — перекидываем в кабинет
      if (window.location.pathname === '/' || window.location.pathname === '/login') {
        setRoute('app', '/app', true)
      } else {
        setRoute('app', '/app', true)
      }
    } else {
      isAuthed.value = false
      setRoute('login', '/login', true)
    }
  } catch {
    isAuthed.value = false
    if (window.location.pathname === '/login') {
      screen.value = 'login'
    } else {
      setRoute('landing', '/', true)
    }
  }
}

function onAuthenticated() {
  isAuthed.value = true
  setRoute('app', '/app', true)
  subscribeWebPush().catch(() => {})
}

async function logout() {
  if (loggingOut.value) return
  loggingOut.value = true
  try {
    await authAPI.logout()
  } catch {
    // даже если сеть отвалилась, сбрасываем экран на вход
  } finally {
    loggingOut.value = false
    isAuthed.value = false
    setRoute('login', '/login', true)
  }
}

onMounted(() => {
  checkSession()
  if (isPWA) {
    window.addEventListener('popstate', applyPath)
  }
})

onBeforeUnmount(() => {
  if (isPWA) {
    window.removeEventListener('popstate', applyPath)
  }
})
</script>

<template>
  <div
    v-if="screen === 'loading'"
    class="flex min-h-screen items-center justify-center bg-[#121316] text-gray-400 text-sm"
  >
    Загрузка...
  </div>

  <LandingView
    v-else-if="screen === 'landing'"
    @launch-web="setRoute('login', '/login')"
  />

  <LoginView
    v-else-if="screen === 'login'"
    @authenticated="onAuthenticated"
    @go-home="setRoute('landing', '/')"
  />

  <App
    v-else
    :show-logout="isPWA"
    @logout="logout"
  />
</template>