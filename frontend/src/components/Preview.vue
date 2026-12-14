<template>
  <NModal style="--wails-draggable:no-drag" :show="showModal" @update:show="changeShow"
          preset="card" class="w-[min(760px,92vw)]" :title="t('index.preview')"
          @after-enter="start" @after-leave="stop">
    <div class="h-[68vh] bg-black flex items-center justify-center" ref="host"></div>
    <div class="flex items-center gap-2 mt-3 text-sm">
      <span class="flex-1" :class="error ? 'text-red-500' : 'opacity-75'">{{ error || source }}</span>
      <NButton v-if="error" size="small" @click="start">{{ t('index.retry_preview') }}</NButton>
      <NButton v-if="previewRow?.Status === 'done' && previewRow?.SavePath" size="small" @click="appApi.openFolder({filePath: previewRow.SavePath})">{{ t('index.open_location') }}</NButton>
    </div>
  </NModal>
</template>

<script setup lang="ts">
import {ref, onBeforeUnmount} from 'vue'
import 'video.js/dist/video-js.css'
import videojs from 'video.js'
import flvjs from 'flv.js'
import type Player from 'video.js/dist/types/player'
import {useI18n} from 'vue-i18n'
import {OpenPlayback, ClosePlayback} from '../../wailsjs/go/core/Bind'
import appApi from '@/api/app'
import type {appType} from '@/types/app'
// @ts-ignore
import {getDecryptionArray} from '@/assets/js/decrypt.js'

const {t} = useI18n()
const props = defineProps<{showModal: boolean, previewRow?: appType.MediaInfo}>()
const emit = defineEmits(['update:showModal', 'localSize'])
const host = ref<HTMLDivElement>()
const error = ref('')
const source = ref('')
let video: HTMLVideoElement | undefined
let player: Player | undefined
let live: flvjs.Player | undefined
let token = ''
let generation = 0
let timeout: number | undefined

function stop() {
  generation++
  clearTimeout(timeout)
  if (token) void ClosePlayback(token)
  token = ''
  live?.destroy()
  live = undefined
  player?.dispose()
  player = undefined
  if (video) {
    video.pause()
    video.removeAttribute('src')
    video.load()
    video.remove()
    video = undefined
  }
}
function changeShow(show: boolean) {
  if (!show) stop()
  emit('update:showModal', show)
}
onBeforeUnmount(stop)

function encodePrefix(key: string) {
  const bytes: Uint8Array = getDecryptionArray(key)
  let raw = ''
  for (let i = 0; i < bytes.length; i += 8192) raw += String.fromCharCode(...bytes.subarray(i, i + 8192))
  return btoa(raw)
}

async function start() {
  stop()
  const row = props.previewRow
  if (!props.showModal || !row || !host.value) return
  const local = row.Status === 'done' && !!row.SavePath
  const session = generation
  error.value = ''
  source.value = t(local ? 'index.preview_local' : 'index.preview_online')
  const fail = (reason = local ? 'index.preview_codec' : 'index.preview_failed') => {
    if (session !== generation) return
    error.value = t(reason)
    stop()
  }
  const wait = () => {
    if (session !== generation) return
    clearTimeout(timeout)
    timeout = window.setTimeout(() => fail(), 20000)
  }
  const ready = () => { if (session === generation) clearTimeout(timeout) }
  wait()
  try {
    const el = document.createElement('video')
    video = el
    el.controls = true
    el.playsInline = true
    el.className = 'w-full h-full object-contain'
    host.value.appendChild(el)
    el.addEventListener('error', () => fail())
    el.addEventListener('canplay', ready)
    el.addEventListener('playing', ready)
    el.addEventListener('waiting', wait)
    const base = window.$baseUrl
    if (local || row.DecodeKey) {
      const info = await OpenPlayback(row, local ? '' : encodePrefix(row.DecodeKey))
      if (session !== generation) { void ClosePlayback(info.Token); return }
      token = info.Token
      if (local && info.Size > 0) emit('localSize', row, info.Size)
      el.src = `${base}/api/playback?id=${encodeURIComponent(token)}`
      await el.play()
    } else {
      const url = `${base}/api/preview?url=${encodeURIComponent(row.Url)}`
      if (row.Classify === 'live') {
        if (!flvjs.isSupported()) return fail()
        live = flvjs.createPlayer({type: 'flv', url})
        live.on(flvjs.Events.ERROR, () => fail())
        live.attachMediaElement(el)
        live.load()
        await live.play()
      } else {
        el.classList.add('video-js')
        player = videojs(el, {controls: true, fill: true, preload: 'auto'})
        player.on('error', () => fail())
        player.src({src: url, type: row.ContentType})
        await player.play()
      }
    }
  } catch (e) {
    if (e instanceof DOMException && e.name === 'NotAllowedError') { ready(); return }
    if (e instanceof DOMException && e.name === 'AbortError' && video?.paused) return
    fail(local && !token ? 'index.preview_missing' : undefined)
  }
}
</script>
