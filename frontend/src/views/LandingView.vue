<script setup lang="ts">
import { ref, computed } from 'vue'

const emit = defineEmits<{
  (e: 'launch-web'): void
}>()

const props = withDefaults(
  defineProps<{
    version?: string
    githubReleaseUrl?: string
    androidApkUrl?: string
    /** Ссылка на mp4/webm или embed-ссылку YouTube/Vimeo */
    videoUrl?: string
    /** Превью-картинка (постер) для видео */
    videoPoster?: string
  }>(),
  {
    version: 'v3.0.59',
    githubReleaseUrl: 'https://github.com/',
    androidApkUrl: '#',
    videoUrl: '/presentation.mp4',
    videoPoster: '/poster.jpeg',
  },
)

type ModalPlatform = 'ios' | 'android' | null
type DetectedPlatform = 'ios' | 'android' | 'desktop' | 'unknown'

const activeModal = ref<ModalPlatform>(null)
const isVideoPlaying = ref(false)

function openModal(platform: Exclude<ModalPlatform, null>) {
  activeModal.value = platform
}

function closeModal() {
  activeModal.value = null
}

function scrollToSection(id: string) {
  const el = document.getElementById(id)
  if (el) el.scrollIntoView({ behavior: 'smooth', block: 'start' })
}

const detectedPlatform = computed<DetectedPlatform>(() => {
  if (typeof navigator === 'undefined') return 'unknown'
  const ua = navigator.userAgent || ''
  if (
    /iPhone|iPad|iPod/i.test(ua) ||
    (navigator.platform === 'MacIntel' && navigator.maxTouchPoints > 1)
  ) {
    return 'ios'
  }
  if (/Android/i.test(ua)) return 'android'
  if (/Windows|Linux|Macintosh|X11/i.test(ua)) return 'desktop'
  return 'unknown'
})

const platformHint = computed(() => {
  switch (detectedPlatform.value) {
    case 'ios':
      return { label: 'Установить на iPhone / iPad (PWA)', action: () => openModal('ios') }
    case 'android':
      return {
        label: 'Установить на Android (PWA или APK)',
        action: () => scrollToSection('install'),
      }
    case 'desktop':
      return {
        label: 'Скачать приложение для Windows / Linux',
        action: () => scrollToSection('install'),
      }
    default:
      return null
  }
})

const isDirectVideo = computed(() => {
  const url = (props.videoUrl || '').toLowerCase()
  return url.endsWith('.mp4') || url.endsWith('.webm') || url.endsWith('.ogg')
})

const features = [
  {
    title: 'Работа в любых сетях',
    desc: 'Архитектура Relay + Агент стабильно опрашивает площадки за NAT и отслеживает режим белых списков (БС) с уведомлениями.',
    tag: 'NAT • БС • 24/7',
    icon: 'globe',
  },
  {
    title: 'Автоматизация без скриптов',
    desc: 'Встроенные модули Auto-Reboot, Pool-Guard (защита от подмены пула), Power-Scheduler и управление вводным автоматом (Tuya / eWeLink).',
    tag: '4 плагина из коробки',
    icon: 'bolt',
  },
  {
    title: 'Безопасность уровня банков',
    desc: 'Пароли хешируются Argon2id, конфиги площадок шифруются AES-256-GCM, вход защищён Passkeys (WebAuthn) и TOTP.',
    tag: 'Self-hosted • 2FA',
    icon: 'shield',
  },
  {
    title: 'Лёгкость и скорость',
    desc: 'Один бинарник на Go, встроенная SQLite, телеметрия в реальном времени по SSE и команды через WebSocket — без тяжёлого стека.',
    tag: 'Go + Vue 3 • SSE/WS',
    icon: 'cpu',
  },
]

const steps = [
  {
    num: '01',
    title: 'Агент на площадке',
    desc: 'Собирает телеметрию с Antminer, Whatsminer и Vnish по локальной сети без проброса портов.',
  },
  {
    num: '02',
    title: 'Ваш сервер 24/7',
    desc: 'Хранит зашифрованные конфиги, запускает плагины защиты и отправляет Web Push при авариях.',
  },
  {
    num: '03',
    title: 'Любое устройство',
    desc: 'Управляйте фермой, пулами и питанием из браузера (PWA), с Android, iOS или ПК.',
  },
]
</script>

<template>
  <div class="min-h-screen bg-[#121316] text-white font-sans antialiased flex flex-col">
    <!-- Верхняя панель -->
    <header class="sticky top-0 z-30 flex items-center justify-between px-6 py-4 bg-[#121316]/85 backdrop-blur-md border-b border-[#1f2128]">
      <div class="flex items-center gap-3">
        <div
          class="flex h-9 w-9 items-center justify-center rounded-lg bg-emerald-500/10 border border-emerald-500/25 text-emerald-400"
        >
          <svg class="h-5 w-5" fill="none" viewBox="0 0 24 24" stroke="currentColor" stroke-width="1.8">
            <path
              stroke-linecap="round"
              stroke-linejoin="round"
              d="M9 3v2m6-2v2M9 19v2m6-2v2M5 9H3m2 6H3m18-6h-2m2 6h-2M7 19h10a2 2 0 002-2V7a2 2 0 00-2-2H7a2 2 0 00-2 2v10a2 2 0 002 2zM9 9h6v6H9V9z"
            />
          </svg>
        </div>
        <div>
          <div class="flex items-center gap-2">
            <span class="text-sm font-semibold tracking-tight">ASIC Monitor</span>
            <span class="text-[11px] text-gray-400">{{ props.version }}</span>
          </div>
          <p class="text-[11px] text-gray-500">Система мониторинга майнинг-ферм</p>
        </div>
      </div>

      <nav class="hidden md:flex items-center gap-6 text-xs text-gray-400">
        <button @click="scrollToSection('video')" class="hover:text-white transition">Обзор</button>
        <button @click="scrollToSection('features')" class="hover:text-white transition">Возможности</button>
        <button @click="scrollToSection('how')" class="hover:text-white transition">Как работает</button>
        <button @click="scrollToSection('install')" class="hover:text-white transition">Установка</button>
      </nav>

      <div class="flex items-center gap-3">
        <span class="hidden sm:inline-flex items-center gap-1.5 text-[11px] text-gray-400">
          <svg class="h-3.5 w-3.5 text-emerald-400" fill="none" viewBox="0 0 24 24" stroke="currentColor" stroke-width="2">
            <path
              stroke-linecap="round"
              stroke-linejoin="round"
              d="M12 15v2m-6 4h12a2 2 0 002-2v-6a2 2 0 00-2-2H6a2 2 0 00-2 2v6a2 2 0 002 2zm10-10V7a4 4 0 00-8 0v4h8z"
            />
          </svg>
          HTTPS • 2FA
        </span>
        <button
          @click="emit('launch-web')"
          class="rounded-lg bg-emerald-500 hover:bg-emerald-400 px-3.5 py-1.5 text-xs font-semibold text-[#121316] transition active:scale-[0.98]"
        >
          Войти
        </button>
      </div>
    </header>

    <main class="flex-1 w-full max-w-5xl mx-auto px-4 sm:px-6 space-y-20 sm:space-y-24 py-14 sm:py-20">
      <!-- 1. HERO -->
      <section class="text-center max-w-3xl mx-auto space-y-6">
        <div
          class="inline-flex items-center gap-2 rounded-full border border-emerald-500/25 bg-emerald-500/10 px-3.5 py-1 text-[11px] font-medium text-emerald-400"
        >
          <span class="h-1.5 w-1.5 rounded-full bg-emerald-400"></span>
          Self-hosted мониторинг • Без облака и подписок
        </div>

        <h1 class="text-3xl sm:text-5xl font-semibold tracking-tight leading-[1.12]">
          Полный контроль над майнинг-фермами на вашем сервере
        </h1>

        <p class="text-sm sm:text-base text-gray-400 leading-relaxed max-w-2xl mx-auto">
          Опрос площадок 24/7, мгновенная защита от подмены пулов, управление вводным автоматом и вход с Passkey / TOTP. Один лёгкий сервис вместо громоздких облачных панелей.
        </p>

        <div class="flex flex-col sm:flex-row items-center justify-center gap-3 pt-2">
          <button
            @click="emit('launch-web')"
            class="w-full sm:w-auto rounded-xl bg-emerald-500 hover:bg-emerald-400 px-6 py-3 text-sm font-semibold text-[#121316] transition active:scale-[0.98] shadow-[0_0_24px_rgba(16,185,129,0.2)]"
          >
            Запустить в браузере →
          </button>
          <button
            @click="scrollToSection('video')"
            class="w-full sm:w-auto rounded-xl border border-[#2c303b] bg-[#1a1c22] hover:bg-[#22252e] px-6 py-3 text-sm font-medium text-gray-200 transition inline-flex items-center justify-center gap-2"
          >
            <svg class="h-4 w-4 text-emerald-400" viewBox="0 0 24 24" fill="currentColor">
              <path d="M8 5v14l11-7z" />
            </svg>
            Смотреть презентацию
          </button>
        </div>

        <div v-if="platformHint" class="pt-0.5">
          <button
            type="button"
            @click="platformHint.action()"
            class="inline-flex items-center gap-1.5 text-xs text-sky-400 hover:text-sky-300 transition"
          >
            <span>↓</span>
            <span class="underline underline-offset-4 decoration-sky-500/40">{{ platformHint.label }}</span>
          </button>
        </div>

        <p class="text-[11px] text-gray-500 pt-1">
          Antminer • Whatsminer • Vnish &nbsp;·&nbsp; OpenWrt / Linux / Windows / Android / iOS
        </p>
      </section>

      <!-- 2. ВИДЕО-ПРЕЗЕНТАЦИЯ -->
      <section id="video" class="scroll-mt-24 space-y-3">
        <div
          class="relative aspect-video w-full overflow-hidden rounded-2xl bg-[#16181d] border border-[#252831] shadow-2xl"
        >
          <!-- Если пользователь нажал Play и передан videoUrl -->
          <template v-if="isVideoPlaying && props.videoUrl">
            <video
              v-if="isDirectVideo"
              :src="props.videoUrl"
              :poster="props.videoPoster"
              class="h-full w-full object-cover"
              controls
              autoplay
              playsinline
            />
            <iframe
              v-else
              :src="props.videoUrl"
              class="h-full w-full border-0"
              allow="autoplay; fullscreen; picture-in-picture"
              allowfullscreen
            />
          </template>

          <!-- Превью / заглушка до клика -->
          <button
            v-else
            type="button"
            @click="props.videoUrl ? (isVideoPlaying = true) : undefined"
            class="group relative flex h-full w-full items-center justify-center text-left focus:outline-none"
          >
            <img
              v-if="props.videoPoster"
              :src="props.videoPoster"
              alt="Видео-презентация ASIC Monitor"
              class="absolute inset-0 h-full w-full object-cover opacity-75 transition duration-500 group-hover:scale-[1.01] group-hover:opacity-90"
            />
            <div
              v-else
              class="absolute inset-0 bg-[#14161b] flex items-center justify-center"
            >
              <div class="grid grid-cols-3 gap-3 w-2/3 opacity-[0.07] pointer-events-none">
                <div class="h-16 rounded-xl bg-white"></div>
                <div class="h-16 rounded-xl bg-white"></div>
                <div class="h-16 rounded-xl bg-emerald-400"></div>
                <div class="col-span-3 h-28 rounded-xl bg-white"></div>
              </div>
            </div>

            <div class="absolute inset-0 bg-black/35 group-hover:bg-black/25 transition" />

            <div class="relative z-10 flex flex-col items-center gap-3 px-4 text-center">
              <span
                class="flex h-16 w-16 items-center justify-center rounded-full bg-emerald-500 text-[#121316] shadow-[0_0_32px_rgba(16,185,129,0.4)] transition group-hover:scale-105"
              >
                <svg class="h-7 w-7 translate-x-0.5" viewBox="0 0 24 24" fill="currentColor">
                  <path d="M8 5v14l11-7z" />
                </svg>
              </span>
              <span class="text-sm font-medium text-white">
                {{ props.videoUrl ? 'Смотреть видео-обзор' : 'Здесь будет видео-презентация' }}
              </span>
            </div>
          </button>
        </div>

        <p class="text-center text-xs text-gray-500">
          Живой интерфейс, срабатывание плагинов, массовая смена пулов и управление с телефона
        </p>
      </section>

      <!-- 3. КЛЮЧЕВЫЕ ВОЗМОЖНОСТИ -->
      <section id="features" class="scroll-mt-24 space-y-8">
        <div class="text-center space-y-2">
          <h2 class="text-2xl sm:text-3xl font-semibold tracking-tight">Всё нужное для эксплуатации</h2>
          <p class="text-sm text-gray-400">Без перегруженных графиков и платных подписок за каждый аппарат</p>
        </div>

        <div class="grid grid-cols-1 md:grid-cols-2 gap-4">
          <div
            v-for="item in features"
            :key="item.title"
            class="rounded-2xl bg-[#16181d] border border-[#242730] p-6 space-y-3 hover:border-[#323642] transition"
          >
            <div class="flex items-center justify-between gap-3">
              <div class="flex h-10 w-10 items-center justify-center rounded-xl bg-emerald-500/10 border border-emerald-500/20 text-emerald-400">
                <svg v-if="item.icon === 'globe'" class="h-5 w-5" fill="none" viewBox="0 0 24 24" stroke="currentColor" stroke-width="1.8">
                  <path stroke-linecap="round" stroke-linejoin="round" d="M21 12a9 9 0 01-9 9m9-9a9 9 0 00-9-9m9 9H3m9 9a9 9 0 01-9-9m9 9c1.657 0 3-4.03 3-9s-1.343-9-3-9m0 18c-1.657 0-3-4.03-3-9s1.343-9 3-9" />
                </svg>
                <svg v-else-if="item.icon === 'bolt'" class="h-5 w-5" fill="none" viewBox="0 0 24 24" stroke="currentColor" stroke-width="1.8">
                  <path stroke-linecap="round" stroke-linejoin="round" d="M13 10V3L4 14h7v7l9-11h-7z" />
                </svg>
                <svg v-else-if="item.icon === 'shield'" class="h-5 w-5" fill="none" viewBox="0 0 24 24" stroke="currentColor" stroke-width="1.8">
                  <path stroke-linecap="round" stroke-linejoin="round" d="M12 22s8-4 8-10V5l-8-3-8 3v7c0 6 8 10 8 10z" />
                </svg>
                <svg v-else class="h-5 w-5" fill="none" viewBox="0 0 24 24" stroke="currentColor" stroke-width="1.8">
                  <path stroke-linecap="round" stroke-linejoin="round" d="M9 3v2m6-2v2M9 19v2m6-2v2M5 9H3m2 6H3m18-6h-2m2 6h-2M7 19h10a2 2 0 002-2V7a2 2 0 00-2-2H7a2 2 0 00-2 2v10a2 2 0 002 2zM9 9h6v6H9V9z" />
                </svg>
              </div>
              <span class="text-[11px] font-medium text-gray-500 border border-[#262933] rounded-full px-2.5 py-0.5">
                {{ item.tag }}
              </span>
            </div>

            <h3 class="text-base font-semibold">{{ item.title }}</h3>
            <p class="text-xs sm:text-sm text-gray-400 leading-relaxed">{{ item.desc }}</p>
          </div>
        </div>
      </section>

      <!-- 4. КАК ЭТО РАБОТАЕТ -->
      <section id="how" class="scroll-mt-24 space-y-8">
        <div class="text-center space-y-2">
          <h2 class="text-2xl sm:text-3xl font-semibold tracking-tight">Как это работает</h2>
        </div>

        <div class="grid grid-cols-1 md:grid-cols-3 gap-4">
          <div
            v-for="step in steps"
            :key="step.num"
            class="rounded-2xl bg-[#16181d] border border-[#242730] p-6 space-y-2.5"
          >
            <div class="text-xs font-mono font-semibold text-emerald-400">{{ step.num }}</div>
            <h3 class="text-sm font-semibold">{{ step.title }}</h3>
            <p class="text-xs text-gray-400 leading-relaxed">{{ step.desc }}</p>
          </div>
        </div>
      </section>

      <!-- 5. УСТАНОВКА / ВЫБОР ПЛАТФОРМЫ -->
      <section
        id="install"
        class="scroll-mt-24 rounded-3xl bg-[#16181d] border border-[#22252d] p-6 sm:p-10 shadow-2xl space-y-8"
      >
        <div class="text-center space-y-2">
          <h2 class="text-2xl sm:text-3xl font-semibold tracking-tight">Начать работу</h2>
          <p class="text-sm text-gray-400">Выберите удобную платформу для запуска или установки</p>
        </div>

        <!-- 4 карточки платформ -->
        <div class="grid grid-cols-1 sm:grid-cols-2 lg:grid-cols-4 gap-4">
          <!-- iOS -->
          <div
            class="relative flex flex-col justify-between rounded-2xl border p-5 text-center space-y-4 transition"
            :class="
              detectedPlatform === 'ios'
                ? 'order-first sm:order-none bg-[#1c2028] border-sky-500/60 shadow-[0_0_20px_rgba(14,165,233,0.12)]'
                : 'bg-[#1c1e24] border-[#282b33] hover:border-[#373b46]'
            "
          >
            <span
              v-if="detectedPlatform === 'ios'"
              class="absolute -top-2.5 left-1/2 -translate-x-1/2 whitespace-nowrap rounded-full bg-sky-500 px-2.5 py-0.5 text-[10px] font-semibold text-[#0b1118]"
            >
              Ваше устройство
            </span>
            <div class="space-y-3">
              <div class="mx-auto flex h-11 w-11 items-center justify-center rounded-xl bg-[#252831] text-gray-200">
                <svg class="h-6 w-6" viewBox="0 0 24 24" fill="currentColor">
                  <path
                    d="M16.365 1.43c0 1.14-.493 2.27-1.177 3.08-.744.9-1.99 1.57-2.987 1.57-.12 0-.23-.02-.3-.03-.01-.06-.04-.22-.04-.39 0-1.15.572-2.27 1.206-2.98.804-.94 2.142-1.64 3.248-1.68.03.13.05.28.05.43zm4.565 15.71c-.03.07-.463 1.58-1.518 3.12-.945 1.34-1.94 2.71-3.43 2.71-1.517 0-1.9-.88-3.63-.88-1.698 0-2.302.91-3.67.91-1.377 0-2.332-1.26-3.428-2.8-1.287-1.82-2.323-4.63-2.323-7.28 0-4.28 2.797-6.55 5.552-6.55 1.448 0 2.675.95 3.6.95.865 0 2.222-1.01 3.902-1.01.613 0 2.886.06 4.374 2.19-.13.09-2.383 1.37-2.383 4.19 0 3.26 2.854 4.42 2.955 4.45z"
                  />
                </svg>
              </div>
              <div>
                <h3 class="text-sm font-semibold">iOS (iPhone / iPad)</h3>
                <p class="text-[11px] text-gray-400 mt-0.5">Установить PWA (Инструкция)</p>
              </div>
              <p class="text-[11px] text-gray-500 leading-relaxed">
                Через Safari • Push-уведомления • На весь экран
              </p>
            </div>
            <button
              @click="openModal('ios')"
              class="w-full rounded-lg border py-2 text-xs font-medium text-white transition"
              :class="
                detectedPlatform === 'ios'
                  ? 'border-sky-500/60 bg-sky-500/20 hover:bg-sky-500/30 text-sky-100'
                  : 'border-[#303440] bg-[#242730] hover:bg-[#2c303b]'
              "
            >
              Установить
            </button>
          </div>

          <!-- Android -->
          <div
            class="relative flex flex-col justify-between rounded-2xl border p-5 text-center space-y-4 transition"
            :class="
              detectedPlatform === 'android'
                ? 'order-first sm:order-none bg-[#1c2028] border-sky-500/60 shadow-[0_0_20px_rgba(14,165,233,0.12)]'
                : 'bg-[#1c1e24] border-[#282b33] hover:border-[#373b46]'
            "
          >
            <span
              v-if="detectedPlatform === 'android'"
              class="absolute -top-2.5 left-1/2 -translate-x-1/2 whitespace-nowrap rounded-full bg-sky-500 px-2.5 py-0.5 text-[10px] font-semibold text-[#0b1118]"
            >
              Ваше устройство
            </span>
            <div class="space-y-3">
              <div class="mx-auto flex h-11 w-11 items-center justify-center rounded-xl bg-emerald-500/10 text-emerald-400">
                <svg class="h-6 w-6" viewBox="0 0 24 24" fill="currentColor">
                  <path
                    d="M17.6 9.48l1.84-3.18c.16-.31.04-.69-.26-.85a.637.637 0 0 0-.83.22l-1.88 3.24a11.463 11.463 0 0 0-8.94 0L5.65 5.67a.643.643 0 0 0-.87-.2c-.28.18-.37.54-.22.83L6.4 9.48A10.78 10.78 0 0 0 1 18h22a10.78 10.78 0 0 0-5.4-8.52zM7 15.25a1.25 1.25 0 1 1 0-2.5 1.25 1.25 0 0 1 0 2.5zm10 0a1.25 1.25 0 1 1 0-2.5 1.25 1.25 0 0 1 0 2.5z"
                  />
                </svg>
              </div>
              <div>
                <h3 class="text-sm font-semibold">Android</h3>
                <p class="text-[11px] text-gray-400 mt-0.5">Установить PWA или скачать APK</p>
              </div>
              <p class="text-[11px] text-gray-500 leading-relaxed">
                На выбор • Алерты, фоновый режим, дежурный
              </p>
            </div>
            <div class="flex items-center gap-2">
              <button
                @click="openModal('android')"
                class="flex-1 rounded-lg border py-2 text-[11px] font-medium text-white transition"
                :class="
                  detectedPlatform === 'android'
                    ? 'border-sky-500/60 bg-sky-500/20 hover:bg-sky-500/30 text-sky-100'
                    : 'border-[#303440] bg-[#242730] hover:bg-[#2c303b]'
                "
              >
                PWA
              </button>
              <a
                :href="props.androidApkUrl"
                class="flex-1 rounded-lg border py-2 text-[11px] font-medium text-white transition text-center"
                :class="
                  detectedPlatform === 'android'
                    ? 'border-sky-500/60 bg-sky-500/20 hover:bg-sky-500/30 text-sky-100'
                    : 'border-[#303440] bg-[#242730] hover:bg-[#2c303b]'
                "
              >
                APK
              </a>
            </div>
          </div>

          <!-- Web-версия (всегда главная выделенная) -->
          <div
            class="flex flex-col justify-between rounded-2xl bg-[#1a2220] border border-emerald-500/60 p-5 text-center space-y-4 shadow-[0_0_28px_rgba(16,185,129,0.12)]"
          >
            <div class="space-y-3">
              <div class="mx-auto flex h-11 w-11 items-center justify-center rounded-xl bg-emerald-500 text-[#121316]">
                <svg class="h-6 w-6" fill="none" viewBox="0 0 24 24" stroke="currentColor" stroke-width="2">
                  <path
                    stroke-linecap="round"
                    stroke-linejoin="round"
                    d="M21 12a9 9 0 01-9 9m9-9a9 9 0 00-9-9m9 9H3m9 9a9 9 0 01-9-9m9 9c1.657 0 3-4.03 3-9s-1.343-9-3-9m0 18c-1.657 0-3-4.03-3-9s1.343-9 3-9m-9 9a9 9 0 019-9"
                  />
                </svg>
              </div>
              <div>
                <h3 class="text-sm font-semibold">Web-версия</h3>
                <p class="text-[11px] text-gray-300 mt-0.5">Открыть прямо в браузере</p>
              </div>
              <p class="text-[11px] text-gray-400 leading-relaxed">
                Мгновенный запуск • Без установки • Все функции
              </p>
            </div>
            <button
              @click="emit('launch-web')"
              class="w-full rounded-lg bg-emerald-500 hover:bg-emerald-400 py-2 text-xs font-semibold text-[#121316] transition active:scale-[0.98]"
            >
              Запустить в браузере →
            </button>
          </div>

          <!-- Desktop (PC) -->
          <div
            class="relative flex flex-col justify-between rounded-2xl border p-5 text-center space-y-4 transition"
            :class="
              detectedPlatform === 'desktop'
                ? 'bg-[#1c2028] border-sky-500/60 shadow-[0_0_20px_rgba(14,165,233,0.12)]'
                : 'bg-[#1c1e24] border-[#282b33] hover:border-[#373b46]'
            "
          >
            <span
              v-if="detectedPlatform === 'desktop'"
              class="absolute -top-2.5 left-1/2 -translate-x-1/2 whitespace-nowrap rounded-full bg-sky-500 px-2.5 py-0.5 text-[10px] font-semibold text-[#0b1118]"
            >
              Ваше устройство
            </span>
            <div class="space-y-3">
              <div class="mx-auto flex h-11 w-11 items-center justify-center rounded-xl bg-[#252831] text-gray-200">
                <svg class="h-6 w-6" fill="none" viewBox="0 0 24 24" stroke="currentColor" stroke-width="1.8">
                  <path
                    stroke-linecap="round"
                    stroke-linejoin="round"
                    d="M9.75 17L9 20l-1 1h8l-1-1-.75-3M3 13h18M5 17h14a2 2 0 002-2V5a2 2 0 00-2-2H5a2 2 0 00-2 2v10a2 2 0 002 2z"
                  />
                </svg>
              </div>
              <div>
                <h3 class="text-sm font-semibold">Desktop (PC)</h3>
                <p class="text-[11px] text-gray-400 mt-0.5">Windows / Linux (с GitHub)</p>
              </div>
              <p class="text-[11px] text-gray-500 leading-relaxed">
                Нативное приложение • Локальная сеть • WireGuard
              </p>
            </div>
            <a
              :href="props.githubReleaseUrl"
              target="_blank"
              rel="noopener noreferrer"
              class="block w-full rounded-lg border py-2 text-xs font-medium text-white transition"
              :class="
                detectedPlatform === 'desktop'
                  ? 'border-sky-500/60 bg-sky-500/20 hover:bg-sky-500/30 text-sky-100'
                  : 'border-[#303440] bg-[#242730] hover:bg-[#2c303b]'
              "
            >
              Скачать с GitHub
            </a>
          </div>
        </div>
      </section>
    </main>

    <!-- Футер -->
    <footer class="py-6 border-t border-[#1f2128] text-center text-[11px] text-gray-500 px-4">
      ASIC Monitor {{ props.version }} &nbsp;·&nbsp; AES-256-GCM &nbsp;·&nbsp; Argon2id &nbsp;·&nbsp; Passkey &amp; Google Authenticator
    </footer>

    <!-- Модалка инструкции по установке PWA -->
    <div
      v-if="activeModal"
      class="fixed inset-0 z-50 flex items-center justify-center bg-black/70 px-4 backdrop-blur-xs"
      @click.self="closeModal"
    >
      <div class="w-full max-w-md rounded-2xl bg-[#1a1b1f] border border-[#2a2d36] p-6 space-y-5 shadow-2xl">
        <div class="flex items-start justify-between">
          <div>
            <h3 class="text-base font-semibold">
              {{ activeModal === 'ios' ? 'Установка PWA на iOS' : 'Установка PWA на Android' }}
            </h3>
            <p class="text-xs text-gray-400 mt-0.5">
              {{ activeModal === 'ios' ? 'Через браузер Safari' : 'Через браузер Chrome' }}
            </p>
          </div>
          <button
            @click="closeModal"
            class="rounded-lg p-1 text-gray-400 hover:bg-[#252831] hover:text-white transition"
            aria-label="Закрыть"
          >
            <svg class="h-5 w-5" fill="none" viewBox="0 0 24 24" stroke="currentColor" stroke-width="2">
              <path stroke-linecap="round" stroke-linejoin="round" d="M6 18L18 6M6 6l12 12" />
            </svg>
          </button>
        </div>

        <ol v-if="activeModal === 'ios'" class="space-y-3 text-xs text-gray-300">
          <li class="flex gap-3">
            <span class="flex h-5 w-5 shrink-0 items-center justify-center rounded-full bg-emerald-500/15 text-emerald-400 font-semibold">1</span>
            <span>Откройте этот сайт в <strong>Safari</strong>.</span>
          </li>
          <li class="flex gap-3">
            <span class="flex h-5 w-5 shrink-0 items-center justify-center rounded-full bg-emerald-500/15 text-emerald-400 font-semibold">2</span>
            <span>Нажмите кнопку <strong>«Поделиться»</strong> (квадрат со стрелкой вверх) внизу экрана.</span>
          </li>
          <li class="flex gap-3">
            <span class="flex h-5 w-5 shrink-0 items-center justify-center rounded-full bg-emerald-500/15 text-emerald-400 font-semibold">3</span>
            <span>Выберите пункт <strong>«На экран “Домой”»</strong> и нажмите <strong>«Добавить»</strong>.</span>
          </li>
          <li class="flex gap-3">
            <span class="flex h-5 w-5 shrink-0 items-center justify-center rounded-full bg-emerald-500/15 text-emerald-400 font-semibold">4</span>
            <span>Запускайте <strong>ASIC Monitor</strong> с иконки на рабочем столе — для получения Push-уведомлений.</span>
          </li>
        </ol>

        <ol v-else class="space-y-3 text-xs text-gray-300">
          <li class="flex gap-3">
            <span class="flex h-5 w-5 shrink-0 items-center justify-center rounded-full bg-emerald-500/15 text-emerald-400 font-semibold">1</span>
            <span>Откройте этот сайт в <strong>Google Chrome</strong>.</span>
          </li>
          <li class="flex gap-3">
            <span class="flex h-5 w-5 shrink-0 items-center justify-center rounded-full bg-emerald-500/15 text-emerald-400 font-semibold">2</span>
            <span>Нажмите на меню <strong>⋮</strong> (три точки) в правом верхнем углу.</span>
          </li>
          <li class="flex gap-3">
            <span class="flex h-5 w-5 shrink-0 items-center justify-center rounded-full bg-emerald-500/15 text-emerald-400 font-semibold">3</span>
            <span>Выберите <strong>«Установить приложение»</strong> или <strong>«Добавить на главный экран»</strong>.</span>
          </li>
          <li class="flex gap-3">
            <span class="flex h-5 w-5 shrink-0 items-center justify-center rounded-full bg-emerald-500/15 text-emerald-400 font-semibold">4</span>
            <span>Подтвердите установку — приложение появится в списке программ.</span>
          </li>
        </ol>

        <div class="flex justify-end pt-1">
          <button
            @click="closeModal"
            class="rounded-lg bg-emerald-500 hover:bg-emerald-400 px-4 py-2 text-xs font-semibold text-[#121316] transition"
          >
            Понятно
          </button>
        </div>
      </div>
    </div>
  </div>
</template>