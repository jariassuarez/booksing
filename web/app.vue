<script setup lang="ts">
interface Book {
  Hash: string
  Title: string
  Author: string
  Format: 'epub' | 'pdf' | 'cbz' | 'cbr' | 'docx' | 'xlsx' | 'xlsm' | 'xls'
  Pages: number
  Description: string
  CoverPath: string
  Series: string
  SeriesIndex: number
  Language: string
  Publisher: string
  ISBN: string
}

useHead({ title: 'Booksing' })
const colorMode = useColorMode()
const route = useRoute()
const router = useRouter()
const pageSize = 9
const books = ref<Book[]>([])
const total = ref(0)
const loading = ref(false)
const failed = ref(false)
const refresh = ref(0)
const search = computed(() => typeof route.query.search === 'string' ? route.query.search : '')
const offset = computed(() => {
  const value = Number(route.query.offset)
  return Number.isSafeInteger(value) && value > 0 ? value : 0
})
const query = ref(search.value)
watch(search, value => { query.value = value })
watch(query, (value, _, cleanup) => {
  if (value === search.value) return
  const timer = setTimeout(() => router.replace({ query: value ? { search: value } : {} }), 200)
  cleanup(() => clearTimeout(timer))
})

watch([search, offset, refresh], async ([q, o], _, cleanup) => {
  const controller = new AbortController()
  const { signal } = controller
  cleanup(() => controller.abort())
  loading.value = true
  failed.value = false
  try {
    const params = new URLSearchParams({ q, o: String(o), l: String(pageSize) })
    const response = await fetch('/api/search?' + params, { signal })
    if (!response.ok) throw new Error('Search unavailable')
    const data: { Items: Book[], Total: number } = await response.json()
    if (signal.aborted) return
    books.value = data.Items
    total.value = data.Total
  } catch {
    if (signal.aborted) return
    failed.value = true
    books.value = []
    total.value = 0
  } finally {
    if (!signal.aborted) loading.value = false
  }
}, { immediate: true })

function move(delta: number) {
  router.push({ query: { search: search.value, offset: Math.max(0, offset.value + delta) } })
}

const uploading = ref(false)
const message = ref('')
async function upload(event: Event) {
  const input = event.target as HTMLInputElement
  const file = input.files?.[0]
  if (!file) return
  const body = new FormData()
  body.set('uploadFile', file)
  uploading.value = true
  message.value = ''
  try {
    const response = await fetch('/api/add', { method: 'POST', body })
    message.value = response.ok ? 'Queued for indexing. Refresh the library in a moment.' : await response.text()
  } catch {
    message.value = 'Upload failed. Check the connection and try again.'
  } finally {
    input.value = ''
    uploading.value = false
  }
}

const selected = ref<Book>()
const opened = ref(false)
const page = ref(0)
const pageError = ref(false)
function details(book: Book) {
  selected.value = book
  page.value = 0
  opened.value = true
}
function showPage(n: number) {
  if (!selected.value || n < 0 || n > selected.value.Pages) return
  page.value = n
  pageError.value = false
}
function onKey(event: KeyboardEvent) {
  if (!opened.value || !page.value) return
  if (event.key === 'ArrowRight') showPage(page.value + 1)
  if (event.key === 'ArrowLeft' && page.value > 1) showPage(page.value - 1)
}
onMounted(() => window.addEventListener('keydown', onKey))
onUnmounted(() => window.removeEventListener('keydown', onKey))
</script>

<template>
  <UContainer class="py-8">
    <header class="flex flex-wrap gap-4 justify-between items-center mb-6">
      <h1 class="text-3xl font-semibold tracking-tight">Booksing</h1>
      <div class="flex items-center gap-3">
        <select v-model="colorMode.preference" aria-label="Theme" class="rounded-md border bg-white dark:bg-gray-900 dark:border-gray-700 px-2 py-1 text-sm">
          <option value="system">System theme</option>
          <option value="light">Light</option>
          <option value="dark">Dark</option>
        </select>
        <UButton color="gray" :loading="loading" @click="refresh++; message = ''">Refresh</UButton>
        <label class="relative rounded-md bg-emerald-700 text-white text-sm font-medium px-4 py-2 focus-within:ring-2">
          {{ uploading ? 'Uploading…' : 'Add book' }}
          <input type="file" class="absolute inset-0 w-full opacity-0 cursor-pointer" accept=".epub,.pdf,.cbz,.cbr,.docx,.xlsx,.xlsm,.xls"
            :disabled="uploading" @change="upload">
        </label>
      </div>
    </header>
    <p v-if="message" role="status" class="mb-4">{{ message }}</p>
    <UInput v-model="query" type="search" size="xl" aria-label="Search books"
      placeholder="Search title, author, series or format" />
    <nav class="flex gap-3 justify-between items-center my-5" aria-label="Search results">
      <UButton color="gray" :disabled="!offset || loading" @click="move(-pageSize)">Previous</UButton>
      <span class="text-sm" aria-live="polite">
        <template v-if="loading">Searching…</template>
        <template v-else-if="books.length">{{ offset + 1 }}–{{ offset + books.length }} of {{ total }}</template>
      </span>
      <UButton color="gray" :disabled="offset + pageSize >= total || loading" @click="move(pageSize)">Next</UButton>
    </nav>
    <p v-if="failed" role="alert">Search unavailable. Try refreshing the library.</p>
    <p v-else-if="!books.length && !loading" class="text-center py-16">
      {{ search || offset ? 'No books found.' : 'Add an EPUB, PDF, comic, Word document or Excel workbook to start your library.' }}
    </p>
    <div class="grid sm:grid-cols-2 lg:grid-cols-3 gap-4">
      <button v-for="book in books" :key="book.Hash" type="button" @click="details(book)"
        class="flex items-center gap-4 rounded-lg border dark:border-gray-700 p-4 text-left hover:border-emerald-600">
        <img :src="book.CoverPath ? '/api/cover?file=' + encodeURIComponent(book.CoverPath) : '/book.png'"
          alt="" loading="lazy" class="object-contain w-1/3 h-44 rounded">
        <span class="min-w-0 break-words">
          <span class="block text-xs tracking-wide uppercase text-emerald-700 dark:text-emerald-300">{{ book.Format }}</span>
          <strong class="block my-1">{{ book.Title }}</strong>
          <span class="text-sm">{{ book.Author }}</span>
        </span>
      </button>
    </div>
  </UContainer>

  <UModal v-model="opened" :fullscreen="page > 0">
    <div v-if="selected && page" class="h-full flex flex-col bg-gray-950 text-white">
      <div class="flex items-center justify-center flex-wrap gap-3 p-3">
        <UButton color="gray" @click="showPage(0)">Details</UButton>
        <UButton :disabled="page <= 1" @click="showPage(page - 1)">Previous</UButton>
        <span>{{ page }} / {{ selected.Pages }}</span>
        <UButton :disabled="page >= selected.Pages" @click="showPage(page + 1)">Next</UButton>
        <UButton color="gray" @click="opened = false">Close</UButton>
      </div>
      <p v-if="pageError" role="alert" class="text-center">This page could not be displayed.</p>
      <img v-else :key="page" :src="'/api/read?hash=' + selected.Hash + '&page=' + page"
        :alt="selected.Title + ', page ' + page" class="min-h-0 flex-1 object-contain" @error="pageError = true">
    </div>
    <article v-else-if="selected" class="p-6 space-y-4 break-words">
      <div class="flex justify-between gap-4 items-start">
        <div>
          <h2 class="text-2xl font-semibold">{{ selected.Title }}</h2>
          <p>{{ selected.Author }}</p>
        </div>
        <UButton color="gray" @click="opened = false">Close</UButton>
      </div>
      <p class="text-sm uppercase tracking-wide">
        {{ [selected.Format, selected.Language, selected.Pages ? selected.Pages + ' pages' : ''].filter(Boolean).join(' · ') }}
      </p>
      <p v-if="selected.Series">{{ selected.Series }} {{ selected.SeriesIndex || '' }}</p>
      <p class="whitespace-pre-line max-h-64 overflow-y-auto">{{ selected.Description }}</p>
      <p class="text-sm">{{ [selected.Publisher, selected.ISBN].filter(Boolean).join(' · ') }}</p>
      <div class="flex gap-3">
        <UButton v-if="selected.Format === 'pdf'" :to="'/api/read?hash=' + selected.Hash" external target="_blank">
          Read PDF
        </UButton>
        <UButton v-if="['cbz', 'cbr'].includes(selected.Format)" @click="showPage(1)">Read comic</UButton>
        <UButton color="gray" :to="'/api/download?hash=' + selected.Hash" external>Download</UButton>
      </div>
    </article>
  </UModal>
</template>
