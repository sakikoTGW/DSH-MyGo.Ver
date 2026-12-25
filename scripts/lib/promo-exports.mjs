// Promo export manifest: one list of source -> generated artifact pairs.
//
// record-promo-exports.mjs writes the hashes after an export;
// check-promo-exports.mjs recomputes them and fails when a source changed
// after the artifact was generated, so an audited sentence cannot be left
// publishing an older image or page.
import { createHash } from 'node:crypto'
import { readFile } from 'node:fs/promises'
import path from 'node:path'

export const MANIFEST_FILE = 'promo/exports.json'

export const EXPORTS = [
  {
    output: 'promo/poster.png',
    sources: [
      'promo/poster.html',
      'promo/tokens.css',
      'promo/art/poster_pipeline.py',
      'promo/art/redraw-type-2x.png',
      'promo/art/workflow-crop.png',
    ],
    regenerate: 'ops\\export-promo.cmd',
  },
  {
    output: 'promo/poster-2x.png',
    sources: [
      'promo/poster.html',
      'promo/tokens.css',
      'promo/art/poster_pipeline.py',
      'promo/art/redraw-type-2x.png',
      'promo/art/workflow-crop.png',
    ],
    regenerate: 'ops\\export-promo.cmd',
  },
  {
    output: 'promo/assets/github-hero.png',
    sources: ['promo/assets/github-hero.html', 'promo/assets/shot-session.png'],
    regenerate: 'ops\\export-promo.cmd',
  },
  {
    output: 'promo/assets/cover.png',
    sources: ['promo/assets/cover.html', 'promo/assets/shot-session.png'],
    regenerate: 'ops\\export-promo.cmd',
  },
  {
    output: 'promo/social-preview.png',
    sources: ['promo/social-preview.svg'],
    regenerate: 'ops\\export-promo.cmd',
  },
  {
    output: 'promo/social-preview@2x.png',
    sources: ['promo/social-preview.svg'],
    regenerate: 'ops\\export-promo.cmd',
  },
  {
    output: 'promo/poster-inkscape.png',
    sources: ['promo/poster-inkscape.svg', 'promo/poster.png'],
    regenerate: 'ops\\export-promo.cmd',
  },
  {
    output: 'promo/overview/index.html',
    sources: [
      'promo/overview/_build/build.mjs',
      'promo/overview/_build/source.html',
      'promo/assets/fonts/Manrope-VF.ttf',
      'promo/assets/fonts/NotoSansSC-Medium.otf',
      'promo/assets/shot-session.png',
      'updates/assets/2026-12-25-release/shelf.png',
      'updates/assets/2026-12-25-release/prompts.png',
      'updates/assets/2026-12-25-release/player.png',
    ],
    regenerate: 'ops\\export-promo.cmd',
  },
]

async function digest(file) {
  const bytes = await readFile(file)
  return createHash('sha256').update(bytes).digest('hex')
}

async function exists(file) {
  try {
    await readFile(file)
    return true
  } catch {
    return false
  }
}

export async function buildManifest(root, entries = EXPORTS) {
  const manifest = {}
  for (const entry of entries) {
    const sources = {}
    for (const source of entry.sources) {
      const absolute = path.join(root, source)
      if (await exists(absolute)) sources[source] = await digest(absolute)
    }
    const output = path.join(root, entry.output)
    manifest[entry.output] = {
      sources,
      outputSha256: (await exists(output)) ? await digest(output) : null,
    }
  }
  return { version: 1, exports: manifest }
}

export async function checkManifest(root, recorded, entries = EXPORTS) {
  const current = await buildManifest(root, entries)
  const problems = []
  for (const entry of entries) {
    const { output } = entry
    const now = current.exports[output]
    const before = recorded?.exports?.[output]
    if (!now.outputSha256) {
      problems.push(`${output}: artefact is missing; run ${entry.regenerate}`)
      continue
    }
    if (!before) {
      problems.push(`${output}: not recorded in ${MANIFEST_FILE}; run ${entry.regenerate}`)
      continue
    }
    for (const source of entry.sources) {
      const currentHash = now.sources[source]
      if (!currentHash) {
        problems.push(`${output}: source ${source} is missing; run ${entry.regenerate}`)
        continue
      }
      if (before.sources?.[source] !== currentHash) {
        problems.push(`${output}: ${source} changed since the last export; run ${entry.regenerate}`)
      }
    }
  }
  return problems
}
