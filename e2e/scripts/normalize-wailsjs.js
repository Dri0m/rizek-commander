const path = require('node:path')
const { pathToFileURL } = require('node:url')

// wails dev regenerates frontend/wailsjs on start without the repository's
// whitespace normalisation; restore it once the run is over.
module.exports = async function normalizeWailsBindings() {
  const script = path.resolve(
    __dirname,
    '../../frontend/scripts/normalize-generated-whitespace.mjs',
  )
  const { normalizeGeneratedWhitespace } = await import(
    pathToFileURL(script).href
  )
  await normalizeGeneratedWhitespace()
}
