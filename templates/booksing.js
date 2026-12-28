const byID = id => document.getElementById(id)
const state = new URLSearchParams(location.hash.slice(1))
const fold = text => text.normalize('NFD').replace(/[\u0300-\u036f]/g,'').toLowerCase()
const tr = (es, en) => document.documentElement.lang === 'es' ? es : en
const collator = new Intl.Collator(document.documentElement.lang, {sensitivity:'accent',numeric:true})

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
    const key = fold([d.key || node.title, d.isbn, d.author, d.kind, d.language, d.publisher, d.series, ...paths].join(' '))
    return {node, values, key}
  })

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
    sort.value = state.get('sort') || ''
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
    byID('query').value = ''
    changed()
  }
  return function filter(words = []) {
    const params = new URLSearchParams()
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
    const found = records.filter(({values,key}) => active.every(s => values[s.name].includes(s.value)) &&
      words.every(word => key.includes(word))).map(record => record.node)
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
  link.append(art,title,author,format)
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
    const words = fold(query.value).split(/\s+/).filter(Boolean)
    const {found, params} = filter(words)
    switch (sort.value) {
      case 'reverse': found.reverse(); break
      case 'author': found.sort((a,b) => collator.compare(a.dataset.author,b.dataset.author)); break
      case 'size': case 'pages': found.sort((a,b) => b.dataset[sort.value] - a.dataset[sort.value]); break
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
      for (const key of ['folder','author']) if (params.has(key)) pdf.set(key,params.get(key))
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
