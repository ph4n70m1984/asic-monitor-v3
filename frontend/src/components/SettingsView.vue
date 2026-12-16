<script setup lang="ts">
import { ref, watch } from 'vue'
import type {
  MonitorThresholds,
  PushSettings,
  PollingSettings,
  VendorCredentials,
  UpdateCheckResult
} from '../types/farm'

const props = defineProps<{
  theme: 'dark' | 'light'
  thresholds: MonitorThresholds
  vendorCreds: VendorCredentials
  polling: PollingSettings
  push: PushSettings
  updateInfo: UpdateCheckResult | null
  checkingUpdate: boolean
  installingUpdate: boolean
  updateStatusMsg: string
  updateErrorMsg: string
  testPushMsg: string
}>()

const emit = defineEmits<{
  (e: 'save-thresholds', val: MonitorThresholds): void
  (e: 'save-vendor-creds', val: VendorCredentials): void
  (e: 'save-polling', val: PollingSettings): void
  (e: 'save-push', val: PushSettings): void
  (e: 'test-push'): void
  (e: 'check-updates'): void
  (e: 'install-update'): void
}>()

const thresholdsForm = ref<MonitorThresholds>({ ...props.thresholds })
const thresholdsSavedMsg = ref(false)

const vendorCredsForm = ref<VendorCredentials>({
  bitmain: { ...props.vendorCreds.bitmain },
  whatsminer: { ...props.vendorCreds.whatsminer },
  vnish: { ...props.vendorCreds.vnish }
})
const vendorCredsSavedMsg = ref(false)
const showVendorPasswords = ref(false)

const pollingForm = ref<PollingSettings>({ ...props.polling })
const pollingSavedMsg = ref(false)
const scanPresets = [0, 2, 5, 15, 30]
const pollPresets = [10, 30, 60, 120]

const pushForm = ref<PushSettings>({ ...props.push })
const pushSavedMsg = ref(false)
const offlinePresets = [1, 3, 5, 10, 15]

watch(() => props.thresholds, (v) => { thresholdsForm.value = { ...v } }, { deep: true })
watch(() => props.vendorCreds, (v) => {
  vendorCredsForm.value = {
    bitmain: { ...v.bitmain },
    whatsminer: { ...v.whatsminer },
    vnish: { ...v.vnish }
  }
}, { deep: true })
watch(() => props.polling, (v) => { pollingForm.value = { ...v } }, { deep: true })
watch(() => props.push, (v) => { pushForm.value = { ...v } }, { deep: true })

const onSaveThresholds = () => {
  emit('save-thresholds', { ...thresholdsForm.value })
  thresholdsSavedMsg.value = true
  setTimeout(() => (thresholdsSavedMsg.value = false), 2500)
}

const onSaveVendorCreds = () => {
  emit('save-vendor-creds', {
    bitmain: { user: vendorCredsForm.value.bitmain.user.trim(), pass: vendorCredsForm.value.bitmain.pass },
    whatsminer: { user: vendorCredsForm.value.whatsminer.user.trim(), pass: vendorCredsForm.value.whatsminer.pass },
    vnish: { user: vendorCredsForm.value.vnish.user.trim(), pass: vendorCredsForm.value.vnish.pass }
  })
  vendorCredsSavedMsg.value = true
  setTimeout(() => (vendorCredsSavedMsg.value = false), 2500)
}

const onSavePolling = () => {
  const payload: PollingSettings = {
    poll_interval_sec: Math.min(3600, Math.max(5, Number(pollingForm.value.poll_interval_sec) || 30)),
    scan_interval_mins: Math.min(1440, Math.max(0, Number(pollingForm.value.scan_interval_mins) ?? 5)),
    duty_mode: Boolean(pollingForm.value.duty_mode)
  }
  pollingForm.value = { ...payload }
  emit('save-polling', payload)
  pollingSavedMsg.value = true
  setTimeout(() => (pollingSavedMsg.value = false), 2500)
}

const onSavePush = () => {
  const payload: PushSettings = {
    enabled: pushForm.value.enabled,
    offlineDelayMins: Math.max(0, Number(pushForm.value.offlineDelayMins) || 0),
    cooldownMins: Math.max(1, Number(pushForm.value.cooldownMins) || 15)
  }
  pushForm.value = { ...payload }
  emit('save-push', payload)
  pushSavedMsg.value = true
  setTimeout(() => (pushSavedMsg.value = false), 2500)
}
</script>

<template>
  <main class="flex-1 max-w-3xl w-full mx-auto p-4 space-y-5">
    <!-- Карточка 1: Уставки мониторинга -->
    <section
      class="p-4 rounded-2xl border space-y-4"
      :class="theme === 'light' ? 'bg-white border-slate-200' : 'bg-[#1a1b1e] border-zinc-800'"
    >
      <div class="flex items-center justify-between">
        <div>
          <h2 class="font-extrabold text-base">Уставки мониторинга и аварий</h2>
          <p class="text-xs" :class="theme === 'light' ? 'text-slate-500' : 'text-zinc-400'">
            Пороги срабатывания индикаторов «Горячие» и «Сбои»
          </p>
        </div>
        <span v-if="thresholdsSavedMsg" class="text-[13px] font-bold text-emerald-600">Сохранено</span>
      </div>

      <div class="grid grid-cols-1 sm:grid-cols-3 gap-3">
        <div>
          <label class="block text-xs font-bold mb-1" :class="theme === 'light' ? 'text-slate-700' : 'text-zinc-400'">
            Мин. хешрейт (TH/s)
          </label>
          <input
            v-model.number="thresholdsForm.min_hashrate_th"
            type="number"
            min="0"
            step="5"
            class="w-full px-3 py-2.5 rounded-xl border text-base font-mono font-bold"
            :class="theme === 'light' ? 'bg-white border-slate-300 text-slate-900' : 'bg-[#121316] border-zinc-700 text-zinc-100'"
          />
        </div>
        <div>
          <label class="block text-xs font-bold mb-1" :class="theme === 'light' ? 'text-slate-700' : 'text-zinc-400'">
            Порог «Горячие» (°C)
          </label>
          <input
            v-model.number="thresholdsForm.hot_temp_c"
            type="number"
            min="30"
            max="110"
            class="w-full px-3 py-2.5 rounded-xl border text-base font-mono font-bold"
            :class="theme === 'light' ? 'bg-white border-slate-300 text-slate-900' : 'bg-[#121316] border-zinc-700 text-zinc-100'"
          />
        </div>
        <div>
          <label class="block text-xs font-bold mb-1" :class="theme === 'light' ? 'text-slate-700' : 'text-zinc-400'">
            Критич. темп. аварии (°C)
          </label>
          <input
            v-model.number="thresholdsForm.alarm_temp_c"
            type="number"
            min="35"
            max="115"
            class="w-full px-3 py-2.5 rounded-xl border text-base font-mono font-bold"
            :class="theme === 'light' ? 'bg-white border-slate-300 text-slate-900' : 'bg-[#121316] border-zinc-700 text-zinc-100'"
          />
        </div>
      </div>

      <button
        @click="onSaveThresholds"
        class="w-full py-3 rounded-xl bg-emerald-600 hover:bg-emerald-500 text-white text-sm font-extrabold"
      >
        Сохранить уставки
      </button>
    </section>

    <!-- Карточка 2: Логин и пароль по производителям ASIC -->
    <section
      class="p-4 rounded-2xl border space-y-4"
      :class="theme === 'light' ? 'bg-white border-slate-200' : 'bg-[#1a1b1e] border-zinc-800'"
    >
      <div class="flex items-center justify-between gap-2">
        <div>
          <h2 class="font-extrabold text-base">Доступ к ASIC (Bitmain / Whatsminer / Vnish)</h2>
          <p class="text-xs" :class="theme === 'light' ? 'text-slate-500' : 'text-zinc-400'">
            Используется, если в настройках площадки логин и пароль не заданы вручную
          </p>
        </div>
        <div class="flex items-center gap-2 shrink-0">
          <span v-if="vendorCredsSavedMsg" class="text-[13px] font-bold text-emerald-600">Сохранено</span>
          <button
            type="button"
            @click="showVendorPasswords = !showVendorPasswords"
            class="px-2.5 py-1.5 rounded-xl border text-xs font-bold transition"
            :class="theme === 'light'
              ? 'bg-slate-100 hover:bg-slate-200 border-slate-300 text-slate-700'
              : 'bg-zinc-800 hover:bg-zinc-700 border-zinc-700 text-zinc-300'"
          >
            {{ showVendorPasswords ? 'Скрыть' : 'Показать' }}
          </button>
        </div>
      </div>

      <div class="space-y-3">
        <!-- Bitmain -->
        <div
          class="p-3 rounded-xl border space-y-2"
          :class="theme === 'light' ? 'bg-amber-50/50 border-amber-200/80' : 'bg-[#121316] border-zinc-800'"
        >
          <div class="flex items-center justify-between">
            <span class="text-xs font-extrabold text-amber-600">Bitmain (Antminer Stock)</span>
            <span class="text-[11px]" :class="theme === 'light' ? 'text-slate-500' : 'text-zinc-400'">по умолч. root / root</span>
          </div>
          <div class="grid grid-cols-2 gap-2.5">
            <input
              v-model="vendorCredsForm.bitmain.user"
              type="text"
              placeholder="Логин (root)"
              class="w-full px-3 py-2 rounded-xl border text-sm font-mono font-bold"
              :class="theme === 'light' ? 'bg-white border-slate-300 text-slate-900' : 'bg-[#1a1b1e] border-zinc-700 text-zinc-100'"
            />
            <input
              v-model="vendorCredsForm.bitmain.pass"
              :type="showVendorPasswords ? 'text' : 'password'"
              placeholder="Пароль (root)"
              class="w-full px-3 py-2 rounded-xl border text-sm font-mono font-bold"
              :class="theme === 'light' ? 'bg-white border-slate-300 text-slate-900' : 'bg-[#1a1b1e] border-zinc-700 text-zinc-100'"
            />
          </div>
        </div>

        <!-- Whatsminer -->
        <div
          class="p-3 rounded-xl border space-y-2"
          :class="theme === 'light' ? 'bg-sky-50/50 border-sky-200/80' : 'bg-[#121316] border-zinc-800'"
        >
          <div class="flex items-center justify-between">
            <span class="text-xs font-extrabold text-sky-600">Whatsminer (MicroBT)</span>
            <span class="text-[11px]" :class="theme === 'light' ? 'text-slate-500' : 'text-zinc-400'">по умолч. super / super</span>
          </div>
          <div class="grid grid-cols-2 gap-2.5">
            <input
              v-model="vendorCredsForm.whatsminer.user"
              type="text"
              placeholder="Логин (super)"
              class="w-full px-3 py-2 rounded-xl border text-sm font-mono font-bold"
              :class="theme === 'light' ? 'bg-white border-slate-300 text-slate-900' : 'bg-[#1a1b1e] border-zinc-700 text-zinc-100'"
            />
            <input
              v-model="vendorCredsForm.whatsminer.pass"
              :type="showVendorPasswords ? 'text' : 'password'"
              placeholder="Пароль (super)"
              class="w-full px-3 py-2 rounded-xl border text-sm font-mono font-bold"
              :class="theme === 'light' ? 'bg-white border-slate-300 text-slate-900' : 'bg-[#1a1b1e] border-zinc-700 text-zinc-100'"
            />
          </div>
        </div>

        <!-- Vnish -->
        <div
          class="p-3 rounded-xl border space-y-2"
          :class="theme === 'light' ? 'bg-emerald-50/50 border-emerald-200/80' : 'bg-[#121316] border-zinc-800'"
        >
          <div class="flex items-center justify-between">
            <span class="text-xs font-extrabold text-emerald-600">Vnish (прошивка Antminer)</span>
            <span class="text-[11px]" :class="theme === 'light' ? 'text-slate-500' : 'text-zinc-400'">по умолч. admin / admin</span>
          </div>
          <div class="grid grid-cols-2 gap-2.5">
            <input
              v-model="vendorCredsForm.vnish.user"
              type="text"
              placeholder="Логин (admin)"
              class="w-full px-3 py-2 rounded-xl border text-sm font-mono font-bold"
              :class="theme === 'light' ? 'bg-white border-slate-300 text-slate-900' : 'bg-[#1a1b1e] border-zinc-700 text-zinc-100'"
            />
            <input
              v-model="vendorCredsForm.vnish.pass"
              :type="showVendorPasswords ? 'text' : 'password'"
              placeholder="Пароль (admin)"
              class="w-full px-3 py-2 rounded-xl border text-sm font-mono font-bold"
              :class="theme === 'light' ? 'bg-white border-slate-300 text-slate-900' : 'bg-[#1a1b1e] border-zinc-700 text-zinc-100'"
            />
          </div>
        </div>
      </div>

      <button
        type="button"
        @click="onSaveVendorCreds"
        class="w-full py-3 rounded-xl bg-emerald-600 hover:bg-emerald-500 text-white text-sm font-extrabold"
      >
        Сохранить пароли ASIC
      </button>
    </section>

    <!-- Карточка 3: Интервалы сканирования и опроса + Режим Дежурный -->
    <section
      class="p-4 rounded-2xl border space-y-4"
      :class="theme === 'light' ? 'bg-white border-slate-200' : 'bg-[#1a1b1e] border-zinc-800'"
    >
      <div class="flex items-center justify-between gap-2">
        <div>
          <h2 class="font-extrabold text-base">Интервалы сканирования и опроса</h2>
          <p class="text-xs" :class="theme === 'light' ? 'text-slate-500' : 'text-zinc-400'">
            Редкий скан подсети снижает нагрузку на CPU, VPN и расход батареи
          </p>
        </div>
        <span v-if="pollingSavedMsg" class="text-[13px] font-bold text-emerald-600">Сохранено</span>
      </div>

      <div class="grid grid-cols-1 sm:grid-cols-2 gap-3">
        <div>
          <label class="block text-xs font-bold mb-1" :class="theme === 'light' ? 'text-slate-700' : 'text-zinc-400'">
            Сканирование подсети (минут)
          </label>
          <input
            v-model.number="pollingForm.scan_interval_mins"
            type="number"
            min="0"
            max="1440"
            step="1"
            class="w-full px-3 py-2.5 rounded-xl border text-base font-mono font-bold"
            :class="theme === 'light' ? 'bg-white border-slate-300 text-slate-900' : 'bg-[#121316] border-zinc-700 text-zinc-100'"
          />
          <div class="flex flex-wrap gap-1.5 mt-2">
            <button
              v-for="m in scanPresets"
              :key="m"
              type="button"
              @click="pollingForm.scan_interval_mins = m"
              class="px-2.5 py-1 rounded-lg text-[11px] font-bold border transition"
              :class="pollingForm.scan_interval_mins === m
                ? 'bg-emerald-600 text-white border-emerald-600'
                : (theme === 'light' ? 'bg-slate-100 hover:bg-slate-200 border-slate-300 text-slate-700' : 'bg-zinc-800 hover:bg-zinc-700 border-zinc-700 text-zinc-300')"
            >
              {{ m === 0 ? 'Вручную' : `${m} мин` }}
            </button>
          </div>
        </div>

        <div>
          <label class="block text-xs font-bold mb-1" :class="theme === 'light' ? 'text-slate-700' : 'text-zinc-400'">
            Опрос известных ASIC (секунд)
          </label>
          <input
            v-model.number="pollingForm.poll_interval_sec"
            type="number"
            min="5"
            max="3600"
            step="5"
            class="w-full px-3 py-2.5 rounded-xl border text-base font-mono font-bold"
            :class="theme === 'light' ? 'bg-white border-slate-300 text-slate-900' : 'bg-[#121316] border-zinc-700 text-zinc-100'"
          />
          <div class="flex flex-wrap gap-1.5 mt-2">
            <button
              v-for="sec in pollPresets"
              :key="sec"
              type="button"
              @click="pollingForm.poll_interval_sec = sec"
              class="px-2.5 py-1 rounded-lg text-[11px] font-bold border transition"
              :class="pollingForm.poll_interval_sec === sec
                ? 'bg-emerald-600 text-white border-emerald-600'
                : (theme === 'light' ? 'bg-slate-100 hover:bg-slate-200 border-slate-300 text-slate-700' : 'bg-zinc-800 hover:bg-zinc-700 border-zinc-700 text-zinc-300')"
            >
              {{ sec }} сек
            </button>
          </div>
        </div>
      </div>

      <label
        class="flex items-center justify-between gap-3 p-3 rounded-xl border cursor-pointer select-none"
        :class="theme === 'light' ? 'bg-slate-50 border-slate-200' : 'bg-[#121316] border-zinc-800'"
      >
        <div>
          <div class="text-sm font-bold">Режим «Дежурный» (фоновый сервис Android)</div>
          <div class="text-[11px]" :class="theme === 'light' ? 'text-slate-500' : 'text-zinc-400'">
            Держит тихое уведомление в шторке и не даёт системе усыпить мониторинг при выключенном экране
          </div>
        </div>
        <input
          v-model="pollingForm.duty_mode"
          type="checkbox"
          class="w-5 h-5 accent-emerald-600 rounded cursor-pointer shrink-0"
        />
      </label>

      <button
        type="button"
        @click="onSavePolling"
        class="w-full py-3 rounded-xl bg-emerald-600 hover:bg-emerald-500 text-white text-sm font-extrabold"
      >
        Сохранить интервалы
      </button>
    </section>

    <!-- Карточка 4: Настройки Push-уведомлений -->
    <section
      class="p-4 rounded-2xl border space-y-4"
      :class="theme === 'light' ? 'bg-white border-slate-200' : 'bg-[#1a1b1e] border-zinc-800'"
    >
      <div class="flex items-center justify-between gap-2">
        <div>
          <h2 class="font-extrabold text-base">Push-уведомления</h2>
          <p class="text-xs" :class="theme === 'light' ? 'text-slate-500' : 'text-zinc-400'">
            Задержка перед отправкой пуша при потере связи или сбое ASIC
          </p>
        </div>
        <span v-if="pushSavedMsg" class="text-[13px] font-bold text-emerald-600">Сохранено</span>
      </div>

      <label
        class="flex items-center justify-between p-3 rounded-xl border cursor-pointer select-none"
        :class="theme === 'light' ? 'bg-slate-50 border-slate-200' : 'bg-[#121316] border-zinc-800'"
      >
        <span class="text-sm font-bold">Уведомления включены</span>
        <input
          v-model="pushForm.enabled"
          type="checkbox"
          class="w-5 h-5 accent-emerald-600 rounded cursor-pointer"
        />
      </label>

      <div class="grid grid-cols-1 sm:grid-cols-2 gap-3" :class="{ 'opacity-50 pointer-events-none': !pushForm.enabled }">
        <div>
          <label class="block text-xs font-bold mb-1" :class="theme === 'light' ? 'text-slate-700' : 'text-zinc-400'">
            Задержка до пуша (минут)
          </label>
          <input
            v-model.number="pushForm.offlineDelayMins"
            type="number"
            min="0"
            max="1440"
            step="1"
            class="w-full px-3 py-2.5 rounded-xl border text-base font-mono font-bold"
            :class="theme === 'light' ? 'bg-white border-slate-300 text-slate-900' : 'bg-[#121316] border-zinc-700 text-zinc-100'"
          />
          <div class="flex flex-wrap gap-1.5 mt-2">
            <button
              v-for="m in offlinePresets"
              :key="m"
              type="button"
              @click="pushForm.offlineDelayMins = m"
              class="px-2.5 py-1 rounded-lg text-[11px] font-bold border transition"
              :class="pushForm.offlineDelayMins === m
                ? 'bg-emerald-600 text-white border-emerald-600'
                : (theme === 'light' ? 'bg-slate-100 hover:bg-slate-200 border-slate-300 text-slate-700' : 'bg-zinc-800 hover:bg-zinc-700 border-zinc-700 text-zinc-300')"
            >
              {{ m }} мин
            </button>
          </div>
        </div>

        <div>
          <label class="block text-xs font-bold mb-1" :class="theme === 'light' ? 'text-slate-700' : 'text-zinc-400'">
            Повторный пуш не чаще (минут)
          </label>
          <input
            v-model.number="pushForm.cooldownMins"
            type="number"
            min="1"
            max="1440"
            step="1"
            class="w-full px-3 py-2.5 rounded-xl border text-base font-mono font-bold"
            :class="theme === 'light' ? 'bg-white border-slate-300 text-slate-900' : 'bg-[#121316] border-zinc-700 text-zinc-100'"
          />
          <p class="text-[11px] mt-2" :class="theme === 'light' ? 'text-slate-500' : 'text-zinc-400'">
            0 мин — уведомлять сразу при обрыве
          </p>
        </div>
      </div>

      <button
        type="button"
        @click="onSavePush"
        class="w-full py-3 rounded-xl bg-emerald-600 hover:bg-emerald-500 text-white text-sm font-extrabold"
      >
        Сохранить настройки пушей
      </button>

      <button
        type="button"
        @click="emit('test-push')"
        class="w-full py-2.5 rounded-xl border text-xs font-extrabold transition"
        :class="theme === 'light'
          ? 'bg-slate-100 hover:bg-slate-200 border-slate-300 text-slate-800'
          : 'bg-zinc-800 hover:bg-zinc-700 border-zinc-700 text-zinc-200'"
      >
        🔔 Тест цветных push-уведомлений (🔴 / 🟢)
      </button>
      <div v-if="testPushMsg" class="text-xs font-bold text-emerald-600 text-center">
        {{ testPushMsg }}
      </div>
    </section>

    <!-- Карточка 5: Обновление приложения -->
    <section
      class="p-4 rounded-2xl border space-y-3"
      :class="theme === 'light' ? 'bg-white border-slate-200' : 'bg-[#1a1b1e] border-zinc-800'"
    >
      <div class="flex items-center justify-between gap-2">
        <div>
          <h2 class="font-extrabold text-base">Обновление приложения</h2>
          <p class="text-xs" :class="theme === 'light' ? 'text-slate-500' : 'text-zinc-400'">
            Текущая версия: v{{ updateInfo?.current_version || '3.0.0' }}
          </p>
        </div>

        <button
          type="button"
          :disabled="checkingUpdate"
          @click="emit('check-updates')"
          class="px-3.5 py-2 rounded-xl border text-xs font-bold transition"
          :class="theme === 'light'
            ? 'bg-slate-100 hover:bg-slate-200 border-slate-300 text-slate-800'
            : 'bg-zinc-800 hover:bg-zinc-700 border-zinc-700 text-zinc-200'"
        >
          {{ checkingUpdate ? 'Проверка...' : 'Проверить' }}
        </button>
      </div>

      <div v-if="updateStatusMsg" class="text-xs font-bold text-emerald-600">
        {{ updateStatusMsg }}
      </div>
      <div v-if="updateErrorMsg" class="text-xs font-bold text-red-500">
        {{ updateErrorMsg }}
      </div>

      <button
        v-if="updateInfo?.has_update"
        type="button"
        :disabled="installingUpdate"
        @click="emit('install-update')"
        class="w-full py-3 rounded-xl bg-sky-600 hover:bg-sky-500 text-white text-sm font-extrabold"
      >
        {{ installingUpdate ? 'Скачивание и установка...' : `Скачать и установить v${updateInfo.latest_version}` }}
      </button>
    </section>
  </main>
</template>