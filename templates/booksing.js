const byID = id => document.getElementById(id)
const state = new URLSearchParams(location.hash.slice(1))
const fold = text => text.normalize('NFD').replace(/[\u0300-\u036f]/g,'').toLowerCase()
const tr = (es, en) => document.documentElement.lang === 'es' ? es : en
const collator = new Intl.Collator(document.documentElement.lang, {sensitivity:'accent',numeric:true})

function initTheme() {
  const root=document.documentElement
  const key='booksing-theme'
  const picker=document.getElementById('theme')
  if(!picker)return
  picker.value=root.dataset.theme||'system'
  picker.onchange=()=>{
    root.dataset.theme=picker.value
    try {localStorage.setItem(key,picker.value)} catch {}
    const url=new URL(location.href)
    url.searchParams.set('theme',picker.value)
    try {history.replaceState(null,'',url)} catch {}
  }
  // Local file storage can be isolated per page. Carry the choice only
  // on catalog links, leaving the original files and downloads alone.
  function carry(event){
    const link=event.target.closest('a[href]')
    if(!link||!root.dataset.theme||location.protocol!=='file:')return
    const url=new URL(link.href)
    if(!url.pathname.endsWith('.html')||url.protocol!=='file:')return
    url.searchParams.set('theme',root.dataset.theme)
    link.href=url.href
  }
  document.addEventListener('click',carry)
  document.addEventListener('auxclick',carry)
}
initTheme()

// Keep matching rules identical on the shelf, directories and text results.
// Canonically equivalent accents match even in case-sensitive searches.
const sensitive = byID('sensitive'), whole = byID('whole')
function matchOptions(changed) {
  for (const box of [sensitive,whole]) {
    box.checked = state.get(box.id) === '1'
    box.onchange = changed
  }
}
function saveMatchOptions(params) {
  for (const box of [sensitive,whole]) if (box.checked) params.set(box.id,'1')
}
const searchKey = text => sensitive.checked ? text.normalize('NFC') : fold(text)
const searchWords = text => searchKey(text).split(/\s+/).filter(Boolean)
const wordChar = /[\p{L}\p{N}\p{M}]/u
function position(text, term, boundary = whole.checked) {
  if (!boundary) return text.indexOf(term)
  for (let pos = text.indexOf(term); pos >= 0; pos = text.indexOf(term, pos+1)) {
    if (wordChar.test(term[0]) && wordChar.test(text[pos-1] || '')) continue
    if (wordChar.test(term.at(-1)) && wordChar.test(text[pos+term.length] || '')) continue
    return pos
  }
  return -1
}
function searchable(text) {
  const accurate = text.normalize('NFC'), simple = fold(accurate)
  return words => {
    const key = sensitive.checked ? accurate : simple
    return words.every(term => position(key,term) >= 0)
  }
}

// On a slow web server, pending thumbnails can occupy every connection
// and block navigation. Only start two nearby covers at once. Local files
// can use the browser's native lazy loader without a network queue.
const waitingCovers = new Set()
let activeCovers = 0
const coverObserver = location.protocol !== 'file:' && window.IntersectionObserver &&
  new IntersectionObserver(entries => {
    for (const {target, isIntersecting} of entries) {
      if (isIntersecting) waitingCovers.add(target)
      else waitingCovers.delete(target)
    }
    loadCovers()
  }, {rootMargin:'240px'})

function loadCovers() {
  for (const image of waitingCovers) {
    if (activeCovers >= 2) break
    waitingCovers.delete(image)
    coverObserver.unobserve(image)
    if (!image.isConnected || !image.dataset.cover) continue
    activeCovers++
    image.onload = image.onerror = () => {
      image.onload = image.onerror = null
      activeCovers--
      loadCovers()
    }
    image.decoding = 'async'
    image.src = image.dataset.cover
    delete image.dataset.cover
  }
}

function watchCovers(root, reset = false) {
  if (reset && coverObserver) {
    coverObserver.disconnect()
    waitingCovers.clear()
  }
  for (const image of root.querySelectorAll('img[data-cover]')) {
    if (coverObserver) coverObserver.observe(image)
    else {
      image.loading = 'lazy'
      image.src = image.dataset.cover
      delete image.dataset.cover
    }
  }
}

// Count each ancestor once per book, even with copies in sibling folders.
function folderPaths(paths) {
  const folders = new Set()
  for (let path of paths) {
    while (path && !folders.has(path)) {
      folders.add(path)
      const end = path.lastIndexOf('/')
      if (end < 0) break
      path = path.slice(0, end)
    }
  }
  return [...folders]
}

function folderTree(changed) {
  const saved = state.get('folder') || ''
  const tree = byID('folder-tree'), search = byID('folder-search')
  const inputs = tree.querySelectorAll('input')
  search.hidden = inputs.length - 1 <= 12
  const rows = Array.from(inputs, input => {
    const item = input.closest('li'), toggle = input.closest('div').querySelector('button')
    const path = input.value
    const row = {item, path, key:fold(input.parentElement.title)}
    input.checked = path === saved
    if (toggle) {
      const children = item.lastElementChild
      row.open = search.hidden || saved === path || saved.startsWith(path + '/')
      row.expand = open => {
        children.hidden = !open
        toggle.setAttribute('aria-expanded', String(open))
        const action = open ? tr("Contraer","Collapse") : tr("Expandir","Expand")
        toggle.setAttribute('aria-label', action + ' ' + path)
      }
      row.expand(row.open)
      toggle.onclick = () => {
        row.open = children.hidden
        row.expand(row.open)
      }
      input.onchange = () => {
        row.open = true
        row.expand(true)
      }
    }
    return row
  })
  if (!tree.querySelector(':checked')) inputs[0].checked = true
  tree.onchange = changed
  search.onkeydown = event => { if (event.key === 'Enter') event.preventDefault() }
  search.oninput = () => {
    const term = fold(search.value.trim())
    const matches = term && new Set(folderPaths(rows.filter(row => row.key.includes(term)).map(row => row.path)))
    for (const row of rows) {
      row.item.hidden = !!(row.path && term && !matches.has(row.path))
      if (row.expand) row.expand(term ? true : row.open)
    }
  }
  byID('options').ontoggle = () => {
    const selected = tree.querySelector(':checked')
    if (selected.offsetHeight) tree.scrollTop = selected.offsetTop - tree.clientHeight/2
  }
  return () => {
    inputs[0].checked = true
    tree.scrollTop = 0
  }
}

function bookFilters(nodes, changed) {
  const records = Array.from(nodes, node => {
    const d = node.dataset
    const paths = Array.isArray(d.folders) ? d.folders : JSON.parse(d.folders)
    const values = {folder:folderPaths(paths), author:[d.author], f:[d.kind?.toUpperCase()],
      language:[d.language], publisher:[d.publisher], series:[d.series]}
    const matches = searchable([d.key || node.title, d.isbn, d.author, d.kind, d.language, d.publisher, d.series, ...paths].join(' '))
    return {node, values, matches}
  })

  matchOptions(changed)
  const resetFolder = folderTree(changed)
  const fields = Array.from(document.querySelectorAll('#options select[name]'), select => {
    const name = select.name
    const choices = new Map()
    for (const {values} of records) {
      for (const value of values[name]) {
        if (value) choices.set(value, (choices.get(value) || 0) + 1)
      }
    }
    const saved = state.get(name)
    if (saved && !choices.has(saved)) choices.set(saved, 0)
    const options = [...choices.keys()].sort(collator.compare).map(value =>
      new Option(value + ' (' + choices.get(value) + ')', value))
    for (const option of options) select.append(option)
    select.disabled = !options.length
    select.value = saved || ''
    select.onchange = changed
    if (options.length > 12) {
      const search = document.createElement('input')
      search.type = 'search'
      search.placeholder = tr("Filtrar lista…","Filter list…")
      search.setAttribute('aria-label', search.placeholder + ' ' + select.labels[0].textContent)
      search.oninput = () => {
        const term = fold(search.value.trim())
        for (const option of options) option.hidden = !option.selected && !fold(option.value).includes(term)
      }
      search.onkeydown = event => { if (event.key === 'Enter') event.preventDefault() }
      select.before(search)
    }
    return select
  })
  const sort = byID('sort'), exact = byID('exact')
  if (sort) {
    const series = byID('series')
    sort.value = state.get('sort') || (series?.value ? 'series' : '')
    if (series) series.onchange = () => {
      if (!sort.value && series.value) sort.value = 'series'
      else if (!series.value && sort.value === 'series') sort.value = ''
      changed()
    }
    if (sort.selectedIndex < 0) sort.selectedIndex = 0
    sort.onchange = changed
  }
  if (exact) {
    exact.checked = state.get('exact') === '1'
    exact.onchange = changed
  }
  byID('reset').onclick = () => {
    resetFolder()
    for (const field of fields) field.value = ''
    for (const input of document.querySelectorAll('#options input[type=search]')) {
      input.value = ''
      input.oninput()
    }
    if (sort) sort.value = ''
    if (exact) exact.checked = false
    sensitive.checked = whole.checked = false
    byID('query').value = ''
    changed()
  }
  return function filter(words = []) {
    const params = new URLSearchParams()
    saveMatchOptions(params)
    const active = [byID('folder').querySelector(':checked'), ...fields].filter(field => field.value)
    const labels = []
    for (const select of active) {
      params.set(select.name, select.value)
      labels.push(select.name === 'folder' ? select.labels[0].title : select.selectedOptions[0].text.replace(/ \(\d+\)$/, ''))
    }
    if (sort?.value) {
      params.set('sort', sort.value)
      labels.push(sort.selectedOptions[0].text)
    }
    if (exact?.checked) {
      params.set('exact','1')
      labels.push(exact.labels[0].textContent)
    }
    byID('selection').textContent = labels.join(' · ')
    const found = records.filter(({values,matches}) => active.every(s => values[s.name].includes(s.value)) &&
      matches(words)).map(record => record.node)
    return {found, params}
  }
}

function remember(params) {
  try { history.replaceState(null,'','#'+params) } catch {}
}

// Keep only the first page in the initial document. Later pages use escaped
// data and native DOM operations, with no HTML built from file metadata.
function card(record) {
  if (record instanceof Element) return record
  const d = record.dataset
  const link = document.createElement('a')
  link.className = 'card'
  link.href = record.href
  for (const [key,value] of Object.entries(d)) link.dataset[key] = key === 'folders' ? JSON.stringify(value) : value
  const art = document.createElement('div')
  art.className = 'art'
  const format = document.createElement('span')
  format.className = 'format'
  format.textContent = d.kind
  if (record.cover) {
    const img = document.createElement('img')
    img.alt = ''
    img.dataset.cover = record.cover
    art.append(img)
  } else {
    const placeholder = document.createElement('div')
    placeholder.className = 'placeholder'
    const name = document.createElement('span')
    name.textContent = record.title
    placeholder.append(format.cloneNode(true), name)
    art.append(placeholder)
  }
  const title = document.createElement('h3'), author = document.createElement('small')
  title.textContent = record.title
  author.textContent = d.author
  link.append(art,title,author)
  if(d.series){
    const series=document.createElement('small')
    series.textContent=d.series+(Number(d.volume)?' · #'+d.volume:'')
    link.append(series)
  }
  link.append(format)
  return link
}

function initShelf() {
  const query = byID('query'), sort = byID('sort'), shelf = byID('shelf')
  const prev = byID('prev'), next = byID('next')
  const rest = byID('more-books')
  const records = [...shelf.children]
  if (rest) {
    for (const record of JSON.parse(rest.textContent)) records.push(record)
    rest.remove()
  }
  const filter = bookFilters(records, refresh)
  records.length = 0
  const pageSize = 36
  query.value = state.get('q') || ''
  let page = Math.max(0, Math.floor(Number(state.get('p')) || 0))
  function refresh() { page = 0; show() }
  function show() {
    const words = searchWords(query.value)
    const {found, params} = filter(words)
    switch (sort.value) {
      case 'series': found.sort((a,b) => collator.compare(a.dataset.series||'',b.dataset.series||'') ||
        (Number(a.dataset.volume)||Infinity)-(Number(b.dataset.volume)||Infinity)); break
      case 'reverse': found.reverse(); break
      case 'author': found.sort((a,b) => collator.compare(a.dataset.author,b.dataset.author)); break
      case 'added': case 'size': case 'pages': found.sort((a,b) => b.dataset[sort.value] - a.dataset[sort.value]); break
    }
    page = Math.min(page, Math.max(0, Math.ceil(found.length / pageSize) - 1))
    const start = page * pageSize, end = Math.min(start + pageSize, found.length)
    shelf.replaceChildren(...found.slice(start,end).map(card))
    watchCovers(shelf, true)
    document.getElementById('count').textContent = found.length ? (start+1)+'–'+end+tr(" de "," of ")+found.length : tr("0 libros","0 books")
    document.getElementById('empty').hidden = found.length > 0
    next.hidden = prev.hidden = found.length <= pageSize
    prev.disabled = page === 0
    next.disabled = end >= found.length
    const link = byID('pdf-link')
    if (link) {
      const pdf = new URLSearchParams()
      for (const key of ['folder','author','sensitive','whole']) if (params.has(key)) pdf.set(key,params.get(key))
      if (['PDF','EPUB','DOCX','XLS','XLSX','XLSM'].includes(params.get('f'))) pdf.set('f',params.get('f'))
      if (query.value.trim()) pdf.set('q',query.value.trim())
      link.hash = pdf.toString()
    }
    if (query.value) params.set('q',query.value)
    if (page) params.set('p',page)
    remember(params)
  }
  query.oninput = refresh
  prev.onclick = () => { page--; show() }
  next.onclick = () => { page++; show() }
  show()
}

function initComic() {
  const images = Array.from(document.querySelectorAll('.comic'))
  const prev = document.getElementById('prev'), next = document.getElementById('next')
  let page = 0
  function turn(delta) {
    page = Math.max(0, Math.min(images.length-1, page + delta))
    images.forEach((image,i) => image.hidden = i !== page)
    document.getElementById('number').textContent = (page+1)+' / '+images.length
    prev.disabled = page === 0
    next.disabled = page === images.length - 1
    if (delta) document.getElementById('read').scrollIntoView()
  }
  prev.onclick = () => turn(-1)
  next.onclick = () => turn(1)
  document.onkeydown = e => { if (e.key === 'ArrowLeft') turn(-1); if (e.key === 'ArrowRight') turn(1) }
  turn(0)
}

if (byID('shelf')) initShelf()
if (document.querySelector('.comic')) initComic()

// A sibling script works with file: URLs. Gzip data stays out of the shelf
// and is loaded only during a search or when the reader is opened.
async function loadIndex(path) {
  const script = document.createElement('script')
  try {
    await new Promise((resolve, reject) => {
      script.onload = resolve
      script.onerror = reject
      script.src = path
      document.head.append(script)
    })
    return script.pdfData
  } finally {
    script.remove()
  }
}

async function decodeIndex(data) {
  const binary = atob(data)
  const bytes = new Uint8Array(binary.length)
  for (let i = 0; i < bytes.length; i++) bytes[i] = binary.charCodeAt(i)
  const stream = new Blob([bytes]).stream().pipeThrough(new DecompressionStream('gzip'))
  return (await new Response(stream).text()).split('\n')
}

async function readTextIndex(path) {
  return decodeIndex(await loadIndex(path))
}

// Must agree with searchFilter in Go. Missing filters on older catalogs
// always fall through to the document search.
function candidateTest(terms) {
  const keys = new Set()
  for (const word of fold(terms.join(' ')).match(/[a-z0-9]{3,}/g) || []) {
    for (let i=2; i<word.length; i++) {
      keys.add((word.charCodeAt(i-2)*131+word.charCodeAt(i-1))*131+word.charCodeAt(i))
    }
  }
  return source => {
    if (!keys.size || !source.dataset.filter) return true
    const bits = atob(source.dataset.filter)
    for (const key of keys) {
      const bit = key % (8*bits.length)
      if (!(bits.charCodeAt(bit>>3) & (1<<(bit%8)))) return false
    }
    return true
  }
}

async function searchDocument({data, kind, terms, matchCase, boundary, phrase}) {
  const lines = await decodeIndex(data)
  const hits = [], [first, ...rest] = terms
  for (let i=0; i<lines.length; i++) {
    const {label,text} = textEntry(kind, lines[i], i)
    const key = matchCase ? text.normalize('NFC') : fold(text)
    const pos = position(key,first,phrase || boundary)
    if (pos<0 || !rest.every(term => position(key,term,boundary)>=0)) continue
    const end = pos+first.length
    hits.push({label, number:i+1,
      before:(pos>85?'…':'') + text.slice(Math.max(0,pos-85),pos),
      match:text.slice(pos,end),
      after:text.slice(end,end+110) + (text.length>end+110?'…':'')})
  }
  return hits
}

// Load sibling scripts on the page (also works on file:), then hand off
// decompression and matching. Use the same functions if workers are blocked.
function searchRunner() {
  let worker, pending
  function stop() {
    worker?.terminate()
    worker = null
    pending?.(null)
    pending = null
  }
  try {
    const code = [
      'const fold = '+fold, 'const wordChar = '+wordChar,
      'const tr = (es,en) => '+(document.documentElement.lang==='es'?'es':'en'),
      position, textEntry, decodeIndex, searchDocument,
      'onmessage = e => searchDocument(e.data).then(postMessage.bind(self), () => postMessage(null))'
    ].join(';\n')
    const url = URL.createObjectURL(new Blob([code], {type:'text/javascript'}))
    try { worker = new Worker(url) } finally { URL.revokeObjectURL(url) }
    worker.onerror = () => {worker?.terminate(); worker=null; pending?.(false); pending=null}
    worker.onmessage = e => {pending?.(e.data); pending = null}
  } catch {stop()}
  return {stop, async run(request) {
    if (!worker) return searchDocument(request)
    const result = await new Promise(resolve => {
      pending = resolve
      worker.postMessage(request)
    })
    if (result === false || (result === null && worker)) return searchDocument(request)
    return result
  }}
}

function textEntry(kind, line, index) {
  if (kind === 'pdf') return {label:tr('Página ','Page ') + (index+1), text:line}
  const [first, second, third] = line.split('\t')
  if (kind === 'epub') {
    const chapter = second || tr('Sección ','Section ') + first
    return {label:chapter+' · ¶'+(index+1), sheet:chapter, text:third}
  }
  if (kind === 'docx') return {label:tr('Párrafo ','Paragraph ') + first, text:second}
  return {label:first + ' · ' + second, sheet:first, cell:second, text:third}
}

function initOfficeReader(reader) {
  const prev = byID('prev'), next = byID('next'), status = byID('number')
  const entries = byID('entries'), sheet = byID('sheet')
  const pageSize = 100
  let loading, lines, pageStart, pageEnd
  const sections = []
  function show(index, highlight) {
    const section = sections.find(s => index >= s.start && index < s.end)
    if (sheet) sheet.value = String(section.start)
    pageStart = section.start + Math.floor((index-section.start)/pageSize)*pageSize
    pageEnd = Math.min(pageStart+pageSize, section.end)
    prev.disabled = pageStart === 0
    next.disabled = pageEnd === lines.length
    status.textContent = (pageStart-section.start+1)+'–'+(pageEnd-section.start)+tr(' de ',' of ')+(section.end-section.start)
    entries.replaceChildren()
    let focus
    for (let i = pageStart; i < pageEnd; i++) {
      const row = textEntry(reader.dataset.kind, lines[i], i)
      const block = document.createElement('div')
      const label = document.createElement('small'), text = document.createElement('p')
      label.textContent = reader.dataset.kind==='epub'?'¶'+(i+1):row.cell || row.label
      text.textContent = row.text
      block.append(label,text)
      if (i === index && highlight) {
        block.className = 'selected-entry'
        focus = block
      }
      entries.append(block)
    }
    if (focus) focus.scrollIntoView({block:'center'})
    else reader.scrollIntoView()
  }
  async function open() {
    const target = new URLSearchParams(location.hash.slice(1)).get('item')
    if (location.hash !== '#read' && !target) return
    reader.hidden = false
    if (!lines) {
      try {
        loading ||= readTextIndex(reader.dataset.index)
        lines = await loading
      } catch {
        loading = null
        status.textContent = tr('No se pudo leer el texto. Abre el original.', 'Could not load text. Open the original.')
        reader.scrollIntoView()
        return
      }
      if (!sections.length) {
        if (sheet) {
          let current
          for (let i = 0; i < lines.length; i++) {
            const name = lines[i].slice(0,lines[i].indexOf('\t'))
            if (current?.name !== name) {
              current = {name, start:i, end:i}
              sections.push(current)
              const title=reader.dataset.kind==='epub'?textEntry('epub',lines[i],i).sheet:name
              sheet.add(new Option(title, String(i)))
            }
            current.end++
          }
          sheet.onchange = () => show(Number(sheet.value), false)
        } else sections.push({start:0, end:lines.length})
        prev.onclick = () => show(pageStart-1, false)
        next.onclick = () => show(pageEnd, false)
      }
    }
    const index = Number(target)-1
    const valid = Number.isInteger(index) && index >= 0 && index < lines.length
    show(valid ? index : 0, valid)
  }
  window.addEventListener('hashchange', open)
  open()
}

if (document.querySelector('.office-reader')) initOfficeReader(byID('read'))
