<template>
  <div class="h-full flex flex-col px-5 pt-5 overflow-y-auto [&::-webkit-scrollbar]:hidden">
    <div class="pb-2 z-40" id="header">
      <NSpace>
        <NButton v-if="isProxy" secondary type="primary" @click.stop="close" style="--wails-draggable:no-drag">
          <span class="inline-block w-1.5 h-1.5 bg-red-600 rounded-full mr-1 animate-pulse"></span>
          {{ t("index.close_grab") }}{{ data.length > 0 ? `&nbsp;${t('index.total_resources', {count: data.length})}` : '' }}
        </NButton>
        <NButton v-else tertiary type="tertiary" @click.stop="open" style="--wails-draggable:no-drag">
          {{ t("index.open_grab") }}{{ data.length > 0 ? `&nbsp;${t('index.total_resources', {count: data.length})}` : '' }}
        </NButton>
        <NSelect style="min-width: 100px;--wails-draggable:no-drag" :placeholder="t('index.grab_type')" v-model:value="resourcesType" multiple clearable
                 :max-tag-count="3" :options="classify"></NSelect>
        <NButtonGroup style="--wails-draggable:no-drag">

          <NButton v-if="rememberChoice" tertiary type="error" @click.stop="clear" style="--wails-draggable:no-drag">
            <template #icon>
              <n-icon>
                <TrashOutline/>
              </n-icon>
            </template>
            {{ t("index.clear_list") }}
          </NButton>
          <n-popconfirm
              v-else
              @positive-click="()=>{rememberChoice=rememberChoiceTmp;clear()}"
              :show-icon="false"
          >
            <template #trigger>
              <NButton tertiary type="error" style="--wails-draggable:no-drag">
                <template #icon>
                  <n-icon>
                    <TrashOutline/>
                  </n-icon>
                </template>
                {{ t("index.clear_list") }}
              </NButton>
            </template>
            <div>
              <div class="flex flex-row items-center text-red-700 my-2 text-base">
                <n-icon>
                  <TrashOutline/>
                </n-icon>
              <p class="ml-1 max-w-xs">{{ t("index.visible_clear") }}</p>
              </div>
              <NCheckbox
                  v-model:checked="rememberChoiceTmp"
              >
                <span class="text-gray-400">{{ t('index.remember_clear_choice') }}</span>
              </NCheckbox>
            </div>
          </n-popconfirm>

          <NButton tertiary type="primary" @click.stop="batchDown">
            <template #icon>
              <n-icon>
                <DownloadOutline/>
              </n-icon>
            </template>
            {{ t('index.batch_download') }}
            <span v-if="checkedRowKeysValue.length">（{{ checkedRowKeysValue.length }}）</span>
          </NButton>
          <NButton tertiary type="info">
            <NPopover placement="bottom" trigger="hover">
              <template #trigger>
                <NIcon size="18" class="">
                  <Apps/>
                </NIcon>
              </template>
              <div class="flex flex-col">
                <NButton tertiary type="error" @click.stop="batchCancel" class="my-1">
                  <template #icon>
                    <n-icon>
                      <CloseOutline/>
                    </n-icon>
                  </template>
                  {{ t('index.cancel_down') }}
                </NButton>
                <NButton tertiary type="warning" @click.stop="batchExport()" class="my-1">
                  <template #icon>
                    <n-icon>
                      <ArrowRedoCircleOutline/>
                    </n-icon>
                  </template>
                  {{ t('index.batch_export') }}
                </NButton>
                <NButton tertiary type="info" @click.stop="showImport=true" class="my-1">
                  <template #icon>
                    <n-icon>
                      <ServerOutline/>
                    </n-icon>
                  </template>
                  {{ t('index.batch_import') }}
                </NButton>
                <NButton tertiary type="primary" @click.stop="batchExport('url')" class="my-1">
                  <template #icon>
                    <n-icon>
                      <ArrowRedoCircleOutline/>
                    </n-icon>
                  </template>
                  {{ t('index.export_url') }}
                </NButton>
              </div>
            </NPopover>
          </NButton>
        </NButtonGroup>
      </NSpace>
      <div class="list-tools flex items-center gap-3 flex-wrap mt-3 mb-1">
        <div class="flex items-center gap-1">
          <button v-for="item in statuses" :key="item.key" class="status-filter" :aria-pressed="statusFilter === item.key" @click="statusFilter = item.key">
            {{ item.label }} <span class="tabular-nums opacity-75">{{ item.count }}</span>
          </button>
        </div>
        <NCheckbox v-model:checked="channelsOnly">{{ t('index.channels_only') }}</NCheckbox>
        <NInput v-model:value="descriptionSearchValue" size="small" clearable :placeholder="t('index.filter_media')" style="flex:1; min-width:160px; max-width:350px; margin-left:auto">
          <template #prefix><NIcon :component="SearchOutline"/></template>
        </NInput>
        <NPopover trigger="click" placement="bottom-end">
          <template #trigger><NButton size="small" secondary>{{ t('index.columns') }}</NButton></template>
          <div class="flex flex-col gap-2 py-1">
            <NCheckbox v-for="(label, key) in options" :key="key" :checked="!hidden.includes(key)" @update:checked="toggleColumn(key)">{{ t(`index.${label}`) }}</NCheckbox>
            <NButton size="small" quaternary type="primary" @click="resetLayout">{{ t('index.reset_layout') }}</NButton>
          </div>
        </NPopover>
      </div>
    </div>
    <div class="flex-1">
      <NDataTable
          class="resource-list"
          table-layout="fixed"
          :key="layoutVersion"
          :columns="visibleColumns"
          :scroll-x="listWidth"
          @unstable-column-resize="saveWidth"
          :data="filteredData"
          :bordered="false"
          :max-height="tableHeight"
          :row-key="rowKey"
          :virtual-scroll="true"
          :header-height="48"
          :height-for-row="()=> 80"
          :checked-row-keys="checkedRowKeysValue"
          @update:checked-row-keys="handleCheck"
          @update:filters="updateFilters"
          style="--wails-draggable:no-drag"
      />
    </div>
    <div class="flex justify-center items-center text-blue-400" id="bottom">
      <span class="cursor-pointer px-2 py-1" @click="BrowserOpenURL(certUrl)">{{ t('footer.cert_download') }}</span>
      <span class="cursor-pointer px-2 py-1" @click="BrowserOpenURL('https://github.com/putyy/res-downloader')">{{ t('footer.source_code') }}</span>
      <span class="cursor-pointer px-2 py-1" @click="BrowserOpenURL('https://github.com/putyy/res-downloader/issues')">{{ t('footer.help') }}</span>
      <span class="cursor-pointer px-2 py-1" @click="BrowserOpenURL('https://github.com/putyy/res-downloader/releases')">{{ t('footer.update_log') }}</span>
    </div>
    <Preview v-model:showModal="showPreviewRow" :previewRow="previewRow" @local-size="onLocalSize"/>
    <ShowLoading :loadingText="loadingText" :isLoading="loading"/>
    <ImportJson v-model:showModal="showImport" @submit="handleImport"/>
    <Password v-model:showModal="showPassword" @submit="handlePassword"/>
  </div>
</template>

<script lang="ts" setup>
import {NButton, NIcon, NImage, NInput, NSpace, NTooltip, NPopover} from "naive-ui"
import {computed, h, onMounted, onUnmounted, ref, watch, reactive} from "vue"
import type {appType} from "@/types/app"
import type {DataTableRowKey, ImageRenderToolbarProps, DataTableFilterState, DataTableBaseColumn} from "naive-ui"
import Preview from "@/components/Preview.vue"
import ShowLoading from "@/components/ShowLoading.vue"
// @ts-ignore
import {getDecryptionArray} from '@/assets/js/decrypt.js'
import {useIndexStore} from "@/stores"
import appApi from "@/api/app"
import Action from "@/components/Action.vue"
import ActionDesc from "@/components/ActionDesc.vue"
import ImportJson from "@/components/ImportJson.vue"
import {useEventStore} from "@/stores/event"
import {BrowserOpenURL, ClipboardSetText} from "../../wailsjs/runtime"
import Password from "@/components/Password.vue"
import ShowOrEdit from "@/components/ShowOrEdit.vue"
import {useI18n} from 'vue-i18n'
import {
  DownloadOutline,
  ArrowRedoCircleOutline,
  ServerOutline,
  SearchOutline,
  Apps,
  TrashOutline, CloseOutline
} from "@vicons/ionicons5"
import {useDialog} from 'naive-ui'
import * as bind from "../../wailsjs/go/core/Bind"
import {Quit} from "../../wailsjs/runtime"
import {DialogOptions} from "naive-ui/es/dialog/src/DialogProvider"
import {formatSize} from "@/func"

const {t} = useI18n()
const eventStore = useEventStore()
const dialog = useDialog()
const isProxy = computed(() => {
  return store.isProxy
})
const certUrl = computed(() => {
  return store.baseUrl + "/api/cert"
})
const data = ref<any[]>([])
const filterClassify = ref<string[]>([])
const channelsOnly = ref(localStorage.getItem('channels-only') === '1')
watch(channelsOnly, value => localStorage.setItem('channels-only', value ? '1' : '0'))
const statusFilter = ref('all')
const isChannel = (row: appType.MediaInfo) => row.Classify === 'video' &&
    (row.OtherData?.wx_channels === '1' || !!row.DecodeKey || /^https?:\/\/(?:[\w-]+\.)*finder\.video\.qq\.com(?=[:/]|$)/i.test(row.Url))
const statusGroup = (row: appType.MediaInfo) => ['running', 'pending'].includes(row.Status) ? 'active' : row.Status
const matchingData = computed(() => {
  let result = data.value
  if (channelsOnly.value) result = result.filter(isChannel)

  if (filterClassify.value.length > 0) {
    result = result.filter(item => filterClassify.value.includes(item.Classify))
  }

  const query = descriptionSearchValue.value.trim().toLowerCase()
  if (query) {
    result = result.filter(item => `${item.Description ?? ''} ${item.OtherData?.wx_author ?? ''}`.toLowerCase().includes(query))
  }

  if (urlSearchValue.value) {
    result = result.filter(item => item.Url?.toLowerCase().includes(urlSearchValue.value.toLowerCase()))
  }

  return result
})
const statuses = computed(() => ['all', 'ready', 'active', 'done', 'error'].map(key => ({
  key, label: t(`index.${key}`), count: key === 'all' ? matchingData.value.length : matchingData.value.filter(row => statusGroup(row) === key).length
})))
const filteredData = computed(() => statusFilter.value === 'all' ? matchingData.value : matchingData.value.filter(row => statusGroup(row) === statusFilter.value))

const store = useIndexStore()
const tableHeight = ref(800)
const resourcesType = ref<string[]>(["all"])

const classifyAlias: { [key: string]: any } = {
  image: computed(() => t("index.image")),
  audio: computed(() => t("index.audio")),
  video: computed(() => t("index.video")),
  m3u8: computed(() => t("index.m3u8")),
  live: computed(() => t("index.live")),
  xls: computed(() => t("index.xls")),
  doc: computed(() => t("index.doc")),
  pdf: computed(() => t("index.pdf")),
  stream: computed(() => t("index.stream")),
  font: computed(() => t("index.font"))
}

const dwStatus = computed<any>(() => {
  return {
    ready: t("index.ready"),
    pending: t("index.pending"),
    running: t("index.running"),
    error: t("index.error"),
    done: t("index.done"),
    handle: t("index.handle")
  }
})

const maxConcurrentDownloads = computed(() => {
  return Math.max(1, Math.floor(store.globalConfig.DownNumber) || 1)
})

const classify = ref([
  {
    value: "all",
    label: computed(() => t("index.all")),
  },
])

const descriptionSearchValue = ref("")
const urlSearchValue = ref("")
const rememberChoice = ref(false)
const rememberChoiceTmp = ref(false)

const metrics = reactive(new Map<string, {text: string, updated: number}>())
const expireMetrics = window.setInterval(() => {
  for (const [id, metric] of metrics) if (Date.now() - metric.updated > 3500) metrics.delete(id)
}, 1000)
onUnmounted(() => clearInterval(expireMetrics))
function clock(seconds: number) {
  return new Date(Math.min(86399, seconds) * 1000).toISOString().slice(seconds >= 3600 ? 11 : 14, 19)
}
const unavailableCovers = reactive(new Set<string>())

const columns = ref<any[]>([
  {
    type: "selection",
    width: 44,
  },
  {
    title: () => {
      return h('div', {class: 'flex items-center'}, [
        t('index.domain'),
        h(NPopover, {
          style: "--wails-draggable:no-drag",
          trigger: 'click',
          placement: 'bottom',
          showArrow: true,
        }, {
          trigger: () => h(NIcon, {
            size: "18",
            class: `ml-1 cursor-pointer ${urlSearchValue.value ? "text-green-600": "text-gray-500"}`,
            onClick: (e: MouseEvent) => e.stopPropagation()
          }, h(SearchOutline)),
          default: () => h('div', {class: 'p-2 w-64'}, [
            h(NInput, {
              value: urlSearchValue.value,
              'onUpdate:value': (val: string) => urlSearchValue.value = val,
              placeholder: t('index.search_description'),
              clearable: true
            }, {
              prefix: () => h(NIcon, {component: SearchOutline})
            })
          ])
        })
      ])
    },
    key: "Domain",
    width: 90,
    render: (row: appType.MediaInfo) => {
      return h(NTooltip, {
        trigger: 'hover',
        placement: 'top'
      }, {
        trigger: () => h('span', {
          class: 'block truncate cursor-default'
        }, row.Domain),
        default: () => row.Url
      })
    }
  },
  {
    title: computed(() => t("index.type")),
    key: "Classify",
    width: 80,
    filterOptions: computed(() => Array.from(classify.value).slice(1)),
    filterMultiple: true,
    filter: (value: string, row: appType.MediaInfo) => {
      return !!~row.Classify.indexOf(String(value))
    },
    render: (row: appType.MediaInfo) => {
      const item = classify.value.find(item => item.value === row.Classify)
      return item ? item.label : row.Classify
    }
  },
  {
    title: computed(() => t("index.preview")),
    key: "Url",
    width: 104,
    render: (row: appType.MediaInfo) => {
      if (row.Classify === 'video' && /^https?:\/\//i.test(row.CoverUrl) && !unavailableCovers.has(row.Id)) {
        const duration = Number(row.OtherData?.wx_duration)
        return h('button', {type: 'button', class: 'relative block w-full h-14 overflow-hidden rounded-md bg-slate-800', title: t('index.preview'),
          onClick: () => { previewRow.value = row; showPreviewRow.value = true }}, [
          h('img', {src: row.CoverUrl, alt: '', loading: 'lazy', referrerpolicy: 'no-referrer', class: 'w-full h-full object-cover', onError: () => unavailableCovers.add(row.Id)}),
          h('span', {class: 'absolute bottom-1 right-1 rounded px-1 text-xs text-white bg-black/70'}, duration > 0 ? `▶ ${clock(duration)}` : '▶')
        ])
      }
      if (row.Classify === "image") {
        return h("div", {
          style: "width: 100%;max-height:42px;overflow:hidden;"
        }, h(NImage, {
          objectFit: "contain",
          height: 42,
          width: 54,
          lazy: true,
          "render-toolbar": renderToolbar,
          src: row.Url
        }))
      }
      return [
        h(
            NButton,
            {
              strong: true,
              tertiary: true,
              type: "info",
              size: "small",
              style: {
                margin: "2px"
              },
              onClick: () => {
                if (row.Classify === "audio" || row.Classify === "video" || row.Classify === "m3u8" || row.Classify === "live") {
                  previewRow.value = row
                  showPreviewRow.value = true
                }
              }
            },
            {
              default: () => {
                if (row.Classify === "audio" || row.Classify === "video" || row.Classify === "m3u8" || row.Classify === "live") {
                  return t("index.preview")
                }
                return t("index.preview_tip")
              }
            }
        ),
      ]
    }
  },
  {
    title: computed(() => t("index.status")),
    key: "Status",
    width: 148,
    render: (row: appType.MediaInfo) => {
      if (row.Status === 'running') {
        const percent = /^(\d+)%$/.exec(row.SavePath)
        return h('div', {class: 'text-xs tabular-nums'}, [
          h('div', {class: 'flex justify-between gap-1 font-medium'}, [percent ? t('index.active') : '', h('span', {class: 'truncate', title: row.SavePath}, row.SavePath || t('index.running'))]),
          h('div', {class: 'my-1 h-1 overflow-hidden rounded-full bg-emerald-500/20'}, [h('div', {class: 'h-full rounded-full bg-emerald-500 transition-all', style: {width: percent ? `${Math.min(100, Number(percent[1]))}%` : '0%'}})]),
          h('div', {class: 'opacity-80 leading-4'}, metrics.get(row.Id)?.text ?? '—')
        ])
      }
      let status = "info"
      if (row.Status === "done" || row.Status === "running") {
        status = "success"
      } else if (row.Status === "pending") {
        status = "warning"
      } else if (row.Status === "error") {
        status = "error"
      }

      return h(
          NButton,
          {
            tertiary: true,
            type: status as any,
            size: "small",
            style: {
              maxWidth: '100%'
            },
            onClick: () => {
              if (row.SavePath && row.Status === "done") {
                appApi.openFolder({filePath: row.SavePath})
              } else if (row.Status === "ready" || row.Status === "error") {
                download(row)
              }
            }
          },
          {
            default: () => {
              const label = dwStatus.value[row.Status as keyof typeof dwStatus]
              return h('span', {class: 'block truncate', style: 'max-width: 64px', title: label}, label)
            }
          }
      )
    }
  },
  {
    title: () => t('index.description'),
    key: "Description",
    render: (row: appType.MediaInfo) => {
      const author = row.OtherData?.wx_author
      const duration = Number(row.OtherData?.wx_duration)
      const meta = [author, duration > 0 ? clock(duration) : ''].filter(Boolean).join(' · ')
      return h('div', [meta ? h('div', {class: 'mb-0.5 text-xs truncate text-emerald-700 dark:text-emerald-400', title: meta}, meta) : null, h(ShowOrEdit, {
        key: row.Id,
        value: row.Description ?? '',
        onUpdateValue(v: string) {
          row.Description = v
          cacheData()
        }
      })])
    }
  },
  {
    title: computed(() => t("index.resource_size")),
    key: "Size",
    width: 116,
    minWidth: 116,
    maxWidth: 116,
    resizable: false,
    sorter: (row1: appType.MediaInfo, row2: appType.MediaInfo) => row1.Size - row2.Size,
    render(row: appType.MediaInfo) {
      if (!(row.Size > 0)) return '—'
      const prefix = row.SizeVerified ? '' : '≈'
      const text = prefix + formatSize(row.Size)
      return h('span', {class: 'block truncate tabular-nums', title: `${prefix}${row.Size.toLocaleString()} B`}, text)
    }
  },
  {
    title: computed(() => t("index.save_path")),
    key: "SavePath",
    width: 126,
    render(row: appType.MediaInfo) {
      const path = row.SavePath
      const done = row.Status === 'done'
      if (!path || (!done && row.Status !== 'error')) return h('span', {class: 'opacity-40'}, '—')
      return h(NPopover, {trigger: 'hover', placement: 'top', style: 'max-width: min(540px, 70vw); overflow-wrap: anywhere; user-select: text'}, {
        trigger: () => done
          ? h('button', {type: 'button', class: 'block w-full truncate text-left text-sky-600 dark:text-sky-400 hover:underline',
              onClick: () => appApi.openFolder({filePath: path})}, path.split(/[\\/]/).pop())
          : h('span', {class: 'block truncate text-red-500'}, path),
        default: () => path
      })
    }
  },
  {
    key: "actions",
    width: 130,
    render(row: appType.MediaInfo, index: number) {
      return h(Action, {key: row.Id, row: row, index: index, onAction: dataAction})
    },
    title() {
      return h(ActionDesc)
    }
  }
])

const options: Record<string, string> = {Domain: 'domain', Classify: 'type', Url: 'preview', Size: 'resource_size', SavePath: 'save_path'}
const layoutVersion = ref(0)
const hidden = ref<string[]>(['Domain', 'Classify'])
const widths = ref<Record<string, number>>({})
try {
  const saved = JSON.parse(localStorage.getItem('resource-layout') || '{}')
  if (Array.isArray(saved.hidden)) hidden.value = saved.hidden.filter((key: string) => Object.keys(options).includes(key))
  if (saved.widths && typeof saved.widths === 'object') {
    delete saved.widths.Size
    widths.value = saved.widths
  }
} catch { /* Use defaults if the previous layout cannot be read. */ }
const minimum: Record<string, number> = {Domain: 80, Classify: 80, Url: 84, Description: 220, Status: 124, SavePath: 88}
const order = ['Url','Description','Domain','Classify','Size','Status','SavePath','actions']
const visibleColumns = computed(() => columns.value.filter(c => !hidden.value.includes(c.key)).map(c => {
  const minWidth = minimum[c.key]
  if (!minWidth) return c
  const saved = widths.value[c.key]
  const maxWidth = c.key === 'Description' ? 1600 : 520
  const width = Number.isFinite(saved) ? Math.min(maxWidth, Math.max(minWidth, saved)) : c.width
  return {...c, minWidth, maxWidth, width, resizable: c.key !== 'Size'}
}).sort((a, b) => order.indexOf(a.key) - order.indexOf(b.key)))
const listWidth = computed(() => visibleColumns.value.reduce((n,c) => n + (c.width || c.minWidth), 0))
function saveWidth(_: number, width: number, column: DataTableBaseColumn) {
  if (column.key === 'Size') return
  widths.value[column.key] = Math.round(width)
}
function toggleColumn(key: string) {
  hidden.value = hidden.value.includes(key) ? hidden.value.filter(k => k !== key) : [...hidden.value, key]
  if (key === 'Domain') urlSearchValue.value = ''
  if (key === 'Classify') filterClassify.value = []
}
function resetLayout() {
  hidden.value = ['Domain', 'Classify']
  widths.value = {}
  filterClassify.value = []
  urlSearchValue.value = ''
  layoutVersion.value++
}
watch([hidden, widths], () => localStorage.setItem('resource-layout', JSON.stringify({hidden: hidden.value, widths: widths.value})), {deep: true})
const checkedRowKeysValue = ref<DataTableRowKey[]>([])
watch(filteredData, rows => {
  if (!checkedRowKeysValue.value.length) return
  const visible = new Set(rows.map(row => row.Id))
  checkedRowKeysValue.value = checkedRowKeysValue.value.filter(id => visible.has(id))
}, {flush: 'sync'})
const showPreviewRow = ref(false)
const previewRow = ref<appType.MediaInfo>()
const loading = ref(false)
const loadingText = ref("")
const showImport = ref(false)
const showPassword = ref(false)
const downloadQueue: appType.MediaInfo[] = []
interface DownloadTask {
  id: string
  row: appType.MediaInfo
  starting: boolean
  cancelling: boolean
}
const activeDownloads = new Map<string, DownloadTask>()
let attempt = 0
let isOpenProxy = false
let isInstall = false

onMounted(() => {
  try {
    window.addEventListener("resize", () => {
      resetTableHeight()
    })
    loading.value = true
    handleInstall().then((is: boolean) => {
      isInstall = true
      loading.value = false
    })

    checkLoading()
    watch(showPassword, () => {
      if (!showPassword.value) {
        checkLoading()
      }
    })
  } catch (e) {
    window.$message?.error(JSON.stringify(e), {duration: 5000})
  }

  buildClassify()

  const temp = localStorage.getItem("resources-type")
  if (temp) {
    resourcesType.value = JSON.parse(temp).res
  } else {
    appApi.setType(resourcesType.value)
  }

  const cache = localStorage.getItem("resources-data")
  if (cache) {
    data.value = JSON.parse(cache)
    for (const row of data.value) {
      if (row.Status === 'pending' || row.Status === 'running') resetDownload(row)
    }
  }

  const choiceCache = localStorage.getItem("remember-clear-choice")
  if (choiceCache === "1") {
    rememberChoice.value = true
  }

  watch(rememberChoice, (n, o) => {
    if (rememberChoice.value) {
      localStorage.setItem("remember-clear-choice", "1")
    } else {
      localStorage.removeItem("remember-clear-choice")
    }
  })

  resetTableHeight()

  eventStore.addHandle({
    type: "newResources",
    event: (res: appType.MediaInfo) => {
      if (store.globalConfig.InsertTail) {
        data.value.push(res)
      } else {
        data.value.unshift(res)
      }
      cacheData()
    }
  })

  let warnedMissingMetadata = false
  eventStore.addHandle({
    type: 'wxMissingMetadata',
    event: () => {
      if (warnedMissingMetadata) return
      warnedMissingMetadata = true
      window.$message?.warning('检测到视频号媒体流，但缺少视频信息。请重新打开视频详情；微信 4.2 可尝试随附的网页兼容工具。', {duration: 8000})
    }
  })
  eventStore.addHandle({type: 'downloadProgress', event: handleDownloadProgress})
})

watch(() => {
  return store.globalConfig.MimeMap
}, () => {
  buildClassify()
})

watch(resourcesType, (n, o) => {
  localStorage.setItem("resources-type", JSON.stringify({res: resourcesType.value}))
  appApi.setType(resourcesType.value)
})

function onLocalSize(row: appType.MediaInfo, bytes: number) {
  if (!Number.isSafeInteger(bytes) || bytes <= 0) return
  const target = data.value.find(item => item.Id === row.Id)
  if (!target || target.Status !== 'done' || target.SavePath !== row.SavePath) return
  if (target.Size === bytes && target.SizeVerified) return
  target.Size = bytes
  target.SizeVerified = true
  cacheData()
}

function cacheData() {
  localStorage.setItem("resources-data", JSON.stringify(data.value))
}

const resetTableHeight = () => {
  try {
    const headerHeight = document.getElementById("header")?.offsetHeight || 0
    const bottomHeight = document.getElementById("bottom")?.offsetHeight || 0
    // @ts-ignore
    const theadHeight = document.getElementsByClassName("n-data-table-thead")[0]?.offsetHeight || 0
    const height = document.documentElement.clientHeight || window.innerHeight
    tableHeight.value = height - headerHeight - bottomHeight - theadHeight - 20
  } catch (e) {
    console.log(e)
  }
}

const buildClassify = () => {
  const mimeMap = store.globalConfig.MimeMap ?? {}
  const seen = new Set()
  classify.value = [
    {value: "all", label: computed(() => t("index.all"))},
    ...Object.values(mimeMap)
        .filter(({Type}) => {
          if (seen.has(Type)) return false
          seen.add(Type)
          return true
        })
        .map(({Type}) => ({
          value: Type,
          label: classifyAlias[Type] ?? Type,
        })),
  ]
}

const dataAction = (row: appType.MediaInfo, index: number, type: string) => {
  switch (type) {
    case "down":
      download(row)
      break
    case "cancel":
      cancelDownloads(new Set([row.Id]))
      break
    case "copy":
      ClipboardSetText(row.Url).then((is: boolean) => {
        if (is) {
          window?.$message?.success(t("common.copy_success"))
        } else {
          window?.$message?.error(t("common.copy_fail"))
        }
      })
      break
    case "json":
      ClipboardSetText(encodeURIComponent(JSON.stringify(row))).then((is: boolean) => {
        if (is) {
          window?.$message?.success(t("common.copy_success"))
        } else {
          window?.$message?.error(t("common.copy_fail"))
        }
      })
      break
    case "open":
      BrowserOpenURL(row.Url)
      break
    case "decode":
      decodeWxFile(row, index)
      break
    case "delete":
      if (row.Status === "pending" || row.Status === "running") {
        window?.$message?.error(t("index.delete_tip"))
        return
      }
      appApi.delete({sign: [row.UrlSign]}).then(() => {
        data.value = data.value.filter(item => item.Id !== row.Id)
        cacheData()
      })
      break
  }
}

const renderToolbar = ({nodes}: ImageRenderToolbarProps) => {
  return [
    nodes.rotateCounterclockwise,
    nodes.rotateClockwise,
    nodes.resizeToOriginalSize,
    nodes.zoomOut,
    nodes.zoomIn,
    nodes.close
  ]
}

const rowKey = (row: appType.MediaInfo) => {
  return row.Id
}

const handleCheck = (rowKeys: DataTableRowKey[]) => {
  checkedRowKeysValue.value = rowKeys
}

const updateFilters = (filters: DataTableFilterState, initiatorColumn: DataTableBaseColumn) => {
  filterClassify.value = Array.isArray(filters.Classify) ? filters.Classify as string[] : []
}

const batchDown = async () => {
  if (checkedRowKeysValue.value.length <= 0) {
    window?.$message?.error(t("index.use_data"))
    return
  }

  if (!store.globalConfig.SaveDirectory) {
    window?.$message?.error(t("index.save_path_empty"))
    return
  }

  data.value.forEach(item => {
    if (checkedRowKeysValue.value.includes(item.Id) && item.Classify !== 'live' && item.Classify !== 'm3u8') {
      download(item)
    }
  })

  checkedRowKeysValue.value = []
}

const batchCancel = () => {
  if (checkedRowKeysValue.value.length <= 0) {
    window?.$message?.error(t("index.use_data"))
    return
  }
  cancelDownloads(new Set(checkedRowKeysValue.value))
  checkedRowKeysValue.value = []
}

const batchExport = (type?: string) => {
  if (checkedRowKeysValue.value.length <= 0) {
    window?.$message?.error(t("index.use_data"))
    return
  }

  if (!store.globalConfig.SaveDirectory) {
    window?.$message?.error(t("index.save_path_empty"))
    return
  }

  loadingText.value = t("common.loading")
  loading.value = true

  let jsonData = data.value.filter(item => checkedRowKeysValue.value.includes(item.Id))

  if (type === "url") {
    jsonData = jsonData.map(item => item.Url)
  } else {
    jsonData = jsonData.map(item => encodeURIComponent(JSON.stringify(item)))
  }

  appApi.batchExport({content: jsonData.join("\n")}).then((res: appType.Res) => {
    loading.value = false
    if (res.code === 0) {
      window?.$message?.error(res.message)
      return
    }
    window?.$message?.success(t("index.import_success"))
    window?.$message?.info(t("index.save_path") + "：" + res.data?.file_name, {
      duration: 5000
    })
  })
}

const uint8ArrayToBase64 = (bytes: any) => {
  return window.btoa(Array.from(bytes, (byte: any) => String.fromCharCode(byte)).join(''))
}

const download = (row: appType.MediaInfo) => {
  if (!store.globalConfig.SaveDirectory) {
    window?.$message?.error(t("index.save_path_empty"))
    return
  }

  const duplicate = (item: appType.MediaInfo) => item.Id === row.Id || item.Url === row.Url
  if (downloadQueue.some(duplicate) || Array.from(activeDownloads.values()).some(task => duplicate(task.row))) return
  row.Status = 'pending'
  row.SavePath = ''
  row.SizeVerified = false
  downloadQueue.push(row)
  checkQueue()
  if (row.Status === 'pending') {
    window.$message?.info(t('index.download_queued', {count: downloadQueue.length}))
  }
}

function resetDownload(row: appType.MediaInfo) {
  row.Status = 'ready'
  row.SavePath = ''
  row.SizeVerified = false
}

function finishDownload(task: DownloadTask, status: 'ready' | 'done' | 'error', path = '') {
  // The HTTP response and progress event can arrive in either order.
  if (!activeDownloads.delete(task.id)) return
  metrics.delete(task.row.Id)
  if (status !== 'done') task.row.SizeVerified = false
  task.row.Status = status
  task.row.SavePath = path
  queueMicrotask(checkQueue)
  cacheData()
}

function handleDownloadProgress(res: appType.DownloadProgress) {
  const task = activeDownloads.get(res.Id)
  if (!task) return
  if (res.Status === 'running' || res.Status === 'done') {
    const bytes = res.Size ?? 0
    task.row.SizeVerified = Number.isSafeInteger(bytes) && bytes > 0
    if (task.row.SizeVerified) task.row.Size = bytes
  }
  if (res.Status === 'running') {
    task.row.SavePath = res.Message
    const speed = res.SpeedBps ?? 0
    const eta = res.RemainingSec ?? -1
    if (speed > 0) {
      const text = `${formatSize(speed)}/s` + (eta >= 0 ? ` · ${t('index.remaining')} ${clock(eta)}` : '')
      metrics.set(task.row.Id, {text, updated: Date.now()})
    } else metrics.delete(task.row.Id)
  }
  else if (res.Status === 'done') finishDownload(task, 'done', res.SavePath)
  else if (res.Status === 'error') finishDownload(task, 'error', res.Message)
  else if (res.Status === 'ready' && res.Message === 'cancelled') finishDownload(task, 'ready')
}

async function startDownload(row: appType.MediaInfo) {
  // Keep the table key stable while isolating retries from late events.
  const id = `${row.Id}-${Date.now()}-${++attempt}`
  const task: DownloadTask = {id, row, starting: true, cancelling: false}
  activeDownloads.set(id, task)
  row.Status = 'running'
  try {
    const decodeStr = row.DecodeKey ? uint8ArrayToBase64(getDecryptionArray(row.DecodeKey)) : ''
    const res = await appApi.download({...row, Id: id, decodeStr})
    if (res.code === 0) throw new Error(res.message)
    task.starting = false
    if (task.cancelling && activeDownloads.has(id)) void cancelActive(task)
  } catch (error) {
    if (!activeDownloads.has(id)) return
    const message = error instanceof Error ? error.message : String(error)
    finishDownload(task, 'error', message)
    window.$message?.error(message)
  }
}

function cancelDownloads(ids: Set<DataTableRowKey>) {
  for (let i = downloadQueue.length - 1; i >= 0; i--) {
    if (ids.has(downloadQueue[i].Id)) resetDownload(downloadQueue.splice(i, 1)[0])
  }
  for (const task of activeDownloads.values()) {
    if (!ids.has(task.row.Id) || task.cancelling) continue
    task.cancelling = true
    if (!task.starting) void cancelActive(task)
  }
  cacheData()
}

async function cancelActive(task: DownloadTask) {
  try {
    const res = await appApi.cancel({id: task.id})
    if (res.code === 0 && res.message !== 'task not found') throw new Error(res.message)
    // Cancel waits for exit, so a missed terminal event cannot strand the slot.
    finishDownload(task, 'ready')
  } catch (error) {
    if (activeDownloads.has(task.id)) {
      task.cancelling = false
      window.$message?.error(error instanceof Error ? error.message : String(error))
    }
  }
}

function checkQueue() {
  while (downloadQueue.length && activeDownloads.size < maxConcurrentDownloads.value) {
    const row = downloadQueue.shift()!
    if (data.value.includes(row)) void startDownload(row)
  }
}

watch(maxConcurrentDownloads, checkQueue)

const open = () => {
  isOpenProxy = true
  store.openProxy().then((res: appType.Res) => {
    if (res.code === 1) {
      return
    }

    if (["darwin", "linux"].includes(store.envInfo.platform)) {
      showPassword.value = true
    } else {
      window.$message?.error(res.message)
    }
  })
}

const close = () => {
  store.unsetProxy()
}

const clear = async () => {
  const selected = new Set(checkedRowKeysValue.value)
  const targets = filteredData.value.filter(row => (!selected.size || selected.has(row.Id)) && statusGroup(row) !== 'active')
  if (!targets.length) return
  const result = await appApi.delete({sign: targets.map(row => row.UrlSign)})
  if (result.code === 0) return window.$message?.error(result.message)
  const ids = new Set(targets.map(row => row.Id))
  data.value = data.value.filter(row => !ids.has(row.Id) || statusGroup(row) === 'active')
  checkedRowKeysValue.value = []
  cacheData()
}

const decodeWxFile = (row: appType.MediaInfo, index: number) => {
  if (!row.DecodeKey) {
    window?.$message?.error(t("index.video_decode_no"))
    return
  }
  appApi.openFileDialog().then((res: appType.Res) => {
    if (res.code === 0) {
      window?.$message?.error(res.message)
      return
    }
    if (res.data.file) {
      loadingText.value = t("index.video_decode_loading")
      loading.value = true
      appApi.wxFileDecode({
        ...row,
        filename: res.data.file,
        decodeStr: uint8ArrayToBase64(getDecryptionArray(row.DecodeKey))
      }).then((res: appType.Res) => {
        loading.value = false
        if (res.code === 0) {
          window?.$message?.error(res.message)
          return
        }
        row.SavePath = res.data.save_path
        row.Status = "done"
        row.SizeVerified = false
        cacheData()
        window?.$message?.success(t("index.video_decode_success"))
      })
    }
  })
}

const handleImport = (content: string) => {
  if (!content) {
    window?.$message?.error(t("view.import_empty"))
    return
  }
  let newItems = [] as any[]
  content.split("\n").forEach((line, index) => {
    try {
      let res = JSON.parse(decodeURIComponent(line))
      if (res && res?.Id) {
        res.Id = res.Id + Math.floor(Math.random() * 100000)
        res.SavePath = ""
        res.Status = "ready"
        res.SizeVerified = false
        newItems.push(res)
      }
    } catch (e) {
      console.log(e)
    }
  })
  if (newItems.length > 0) {
    data.value = [...newItems, ...data.value]
    cacheData()
  }
  showImport.value = false
}

const handlePassword = async (password: string, isCache: boolean) => {
  const res = await appApi.setSystemPassword({password, isCache})
  if (res.code === 0) {
    window.$message?.error(res.message)
    return
  }

  if (isOpenProxy) {
    showPassword.value = false
    store.openProxy()
    return
  }

  handleInstall().then((is: boolean) => {
    if (is) {
      showPassword.value = false
    }
  })
}

const handleInstall = async () => {
  isOpenProxy = false
  const res = await appApi.install()
  if (res.code === 1) {
    store.globalConfig.AutoProxy && store.openProxy()
    return true
  }

  window.$message?.error(res.message, {duration: 5000})

  if (store.envInfo.platform === "windows" && res.message.includes("Access is denied")) {
    window.$message?.error(t("index.win_install_tip"))
  } else if (["darwin", "linux"].includes(store.envInfo.platform)) {
    showPassword.value = true
  }
  return false
}

const checkLoading = () => {
  setTimeout(() => {
    if (loading.value && !isInstall && !showPassword.value) {
      dialog.warning({
        title: t("index.start_err_tip"),
        content: t("index.start_err_content"),
        positiveText: t("index.start_err_positiveText"),
        negativeText: t("index.start_err_negativeText"),
        draggable: false,
        closeOnEsc: false,
        closable: false,
        maskClosable: false,
        onPositiveClick: () => {
          bind.ResetApp()
        },
        onNegativeClick: () => {
          Quit()
        }
      } as DialogOptions)
    }
  }, 6000)
}
</script>

<style scoped>
.list-tools { --wails-draggable: no-drag; }
.status-filter { padding: 5px 9px; border-radius: 6px; font-size: 13px; }
.status-filter:hover { background: rgba(128,128,128,.1); }
.status-filter[aria-pressed=true] { color: #07835e; background: rgba(16,185,129,.13); font-weight: 600; }
.dark .status-filter[aria-pressed=true] { color: #4adeae; }
.resource-list :deep(td.n-data-table-td) {
  height: 80px;
  padding: 8px;
}
</style>
