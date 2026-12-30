<script setup lang="ts">
import { ref } from 'vue';
import type { Update } from '@tauri-apps/plugin-updater';
import { relaunch } from '@tauri-apps/plugin-process';
import { Download, RefreshCw, X } from 'lucide-vue-next';

const props = defineProps<{
  update: Update;
}>();

const emit = defineEmits<{
  (e: 'dismiss'): void;
}>();

const downloading = ref(false);
const percent = ref<number | null>(null);
const statusText = ref('');
const errorText = ref('');

async function startUpdate() {
  downloading.value = true;
  errorText.value = '';
  percent.value = 0;
  statusText.value = 'Скачивание...';

  let downloaded = 0;
  let contentLength = 0;

  try {
    await props.update.downloadAndInstall((event) => {
      switch (event.event) {
        case 'Started':
          contentLength = event.data.contentLength ?? 0;
          break;
        case 'Progress':
          downloaded += event.data.chunkLength;
          if (contentLength > 0) {
            percent.value = Math.min(100, Math.round((downloaded / contentLength) * 100));
          } else {
            percent.value = null;
          }
          break;
        case 'Finished':
          percent.value = 100;
          statusText.value = 'Установка и перезапуск...';
          break;
      }
    });

    await relaunch();
  } catch (e) {
    errorText.value = String(e);
    downloading.value = false;
  }
}
</script>

<template>
  <div class="w-full px-4 py-2 bg-emerald-600/15 border-b border-emerald-500/30 flex items-center justify-between gap-4 text-xs shrink-0">
    <div class="flex items-center gap-3 min-w-0 flex-1">
      <span class="font-medium text-emerald-300 shrink-0">
        Доступна новая версия {{ update.version }}
      </span>

      <span v-if="errorText" class="text-red-400 truncate">
        Ошибка: {{ errorText }}
      </span>

      <template v-else-if="downloading">
        <div class="flex-1 max-w-xs h-1.5 rounded-full bg-zinc-800 overflow-hidden">
          <div
            v-if="percent !== null"
            class="h-full bg-emerald-500 transition-all duration-150"
            :style="{ width: `${percent}%` }"
          />
          <div
            v-else
            class="h-full w-1/3 bg-emerald-500 rounded-full animate-pulse"
          />
        </div>
        <span class="text-zinc-300 tabular-nums shrink-0">
          {{ percent !== null ? `${percent}%` : statusText }}
        </span>
      </template>

      <span v-else-if="update.body" class="text-zinc-400 truncate">
        {{ update.body }}
      </span>
    </div>

    <div class="flex items-center gap-2 shrink-0">
      <button
        v-if="!downloading"
        @click="startUpdate"
        class="px-3 py-1 rounded-md bg-emerald-600 hover:bg-emerald-500 text-white font-medium inline-flex items-center gap-1.5 transition-colors"
      >
        <Download class="w-3.5 h-3.5" />
        Обновить
      </button>
      <span v-else class="inline-flex items-center gap-1.5 text-emerald-300">
        <RefreshCw class="w-3.5 h-3.5 animate-spin" />
        Загрузка
      </span>

      <button
        v-if="!downloading"
        @click="emit('dismiss')"
        class="p-1 rounded text-zinc-400 hover:text-zinc-100"
        title="Скрыть"
      >
        <X class="w-3.5 h-3.5" />
      </button>
    </div>
  </div>
</template>