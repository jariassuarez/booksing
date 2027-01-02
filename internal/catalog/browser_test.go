package catalog

import (
	"bytes"
	"context"
	"io"
	"os"
	"os/exec"
	"path/filepath"
	"testing"
	"time"

	"github.com/jariassuarez/booksing/v12/internal/testutil"
)

// Run against actual file URLs, with no network service or persistent profile.
func TestCatalogBrowser(t *testing.T) {
	browser := os.Getenv("BOOKSING_TEST_BROWSER")
	if browser == "" {
		t.Skip("set BOOKSING_TEST_BROWSER to a Chromium executable")
	}
	in, out := t.TempDir(), t.TempDir()
	for name, text := range map[string]string{"a.epub": "Café con leche", "b.epub": "Winter morning"} {
		testutil.Check(t, os.WriteFile(filepath.Join(in, name), testSearchBook(t, text), 0600))
	}
	testutil.Check(t, Generate(Options{Input: in, Output: out, Lang: "en", EPUBText: true}, io.Discard))
	runPage := func(name, script string) {
		t.Helper()
		path := filepath.Join(out, name)
		html := bytes.Replace(testutil.ReadFile(t, path), []byte("</body>"), []byte("<script>\n"+script+"\n</script></body>"), 1)
		testutil.Check(t, os.WriteFile(path, html, 0600))
		ctx, cancel := context.WithTimeout(t.Context(), 30*time.Second)
		defer cancel()
		cmd := exec.CommandContext(ctx, browser, "--headless", "--disable-gpu", "--disable-background-networking", "--no-first-run", "--user-data-dir="+t.TempDir(), "--virtual-time-budget=12000", "--dump-dom", string(OriginalURL(path)))
		result, err := cmd.CombinedOutput()
		if err != nil || !bytes.Contains(result, []byte(`<body data-check="passed"`)) {
			t.Fatalf("%s browser check failed (%v)\n%s", name, err, result[:min(len(result), 2400)])
		}
	}
	runPage("manage.html", `
  edit(books[0])
  byID('author').value='Edited Author'
  byID('correction').requestSubmit()
  const patch=edits.Books[books[0].Hash]
  const picker=byID('theme')
  picker.value='dark'
  picker.onchange()
  if(patch?.Author==='Edited Author' && !('Title' in patch) &&
     getComputedStyle(document.documentElement).colorScheme==='dark')
    document.body.dataset.check='passed'
 `)
	runPage("pdf-search.html", `
  // Let the background worker run before Chromium exhausts virtual time.
  const tick=setInterval(()=>{},1)
  let usedWorker=false, loads=0
  window.Worker=class extends Worker {
    constructor(url){
      super(url)
      this.addEventListener('message',e=>{if(e.data)usedWorker=true})
    }
  }
  const load=loadIndex
  loadIndex=path=>{loads++;return load(path)}
  async function find(value) {
    query.value=value
    await search({preventDefault(){}})
    return hits.length
  }
  ;(async()=>{
    if(await find('cafe')!==1 || !usedWorker || loads!==1 || hits[0].match!=='Café')return
    window.Worker=undefined
    if(await find('"Café con"')!==1)return
    sensitive.checked=true
    if(await find('cafe')!==0)return
    whole.checked=true
    if(await find('morn')!==0 || await find('morning')!==1)return
    clearInterval(tick)
    document.body.dataset.check='passed'
  })()
 `)
}
