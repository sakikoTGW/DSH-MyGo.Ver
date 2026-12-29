# DSH-MyGo · MyGo Arc（弧）

桌面前端以 **[MyGo Arc 设计规范](docs/mygo-arc.md)** 为准。修改任何可见表面、文案或交互前，须先阅读该规范和 [AGENTS.md](AGENTS.md)。下文保留专项决策与历史资料。海报的材质、构图和早期深色截图要求只约束对应宣传作品。GenUI 专项只约束其渲染范围。

## Desktop and Pocket decisions

- Every visible part of the desktop UI should earn its space. Give each control a clear silhouette, place it deliberately and make its response to touch or pointer movement feel specific to its purpose. Review the actual resting surface as closely as the animation. Avoid repetitive icon-and-label rows and decorative filler.
- Pocket keeps Liquid Glass visible at rest through soft refraction, a curved highlight and legible foreground controls. A single moving lens follows interaction. Peel the contact toward the drag direction until the two edges meet on one fine hyperbolic arc, then retract it quickly. Keep the window under the pointer and omit drop banners and target rectangles.
- Reuse the same glass outline as the launcher flows into playback. The level meter becomes the seek bar. The actual album cover expands into a sleeve, with a record the listener can turn to seek. Keep editing tools out of the listening surface until requested.

## Poster campaign brief · original dark capture

- The original poster used a dark DSH capture. Keep its pale artwork distinct from that capture. The desktop supports light and dark themes.
- Keep DSH-MyGo identified as a Go desktop implementation through the project name and product description. Production provenance and distribution caveats belong in project documentation; they must not become poster copy.
- Public poster text serves the reader: project identity, concrete workflows, the four goals and the project link. The user explicitly rejected “原创翻刻台概念图 / 非软件界面截图”, “非官方发行”, “未签名验证构建”, “以下并非当前完成声明” and English self-credit. The compositor's `validate_poster_copy` rejects those previous mistakes. State the targets once under “重写目标”; do not repeat defensive qualifiers.
- Keep the user-directed surface warm, light, matte aluminum, with low-harshness contrast. This is the print substrate, not a license to put a generic metal object in the center.
- The four user goals stay intact and are presented as goals, not verified achievements. Goal 4 is “接口为官方的超集”; do not broaden it to all official capabilities or rewrite 接口 as 界面.
- The user says the prior designs contain too little information. Distinguish verified current-build workflows from future hard goals; add concrete, sourced product detail rather than filler.
- Explicitly rejected composition: tiny brand strip + giant slogan + centered CGI symbol + four numbered feature rows + hairline footer. Do not repeat this template with a new object.
- Use custom typography and print/material processes, informed by real open-source desktop products and contemporary type work; borrow techniques, never layout or identity. The user rejected stock glyphs laid across strips and rectangles. Draw the display letter contours, vary pressure and counter-space, and make the type participate in the same material action as the image.
- Use tightly cropped, genuine product screenshots to show concrete work, with the upstream logo excluded. Never fabricate application UI. Keep the actual dark capture visually distinct from the illustration; put crop coordinates and source attribution in the asset documentation.
- Avoid capability cards, generic glossy CGI, decorative node maps, all-over RGB offset, checkerboard pixels, and blue AI glow.
- Noto Sans SC and Manrope are available local OFL fonts; retain their license notices.

## GenUI plugin surfaces — December 7, 2026

- Scope: GenUI is MyGo Core's native client implementation (`internal/features/genui`), imported by the desktop host to render the `dsh-ui` fence inside a reply. It is not the desktop shell and not the product; this direction covers only the GenUI surfaces.
- The user explicitly chooses a light, restrained frosted-glass language for all 65 GenUI components. This scoped direction supersedes the earlier dark-product default for these surfaces; it does not redesign the desktop shell or campaign art.
- Readability comes first: dark slate text, clearly readable secondary labels, quiet blue emphasis, pale neutral content surfaces. Use translucent material for floating controls and popovers, with sufficient tint behind text; do not blur or wash out the content itself.
- One consistent scale: 12px metadata, 13px controls, 14px body, 18px section titles; larger sizes only for authored headings, metrics or content. Use 4px spacing increments, 10px control corners, 14px surfaces. Tables, code and trees retain useful density.
- Controls must show hover, press, keyboard focus and changed state. Use short, interruptible transitions that respect reduced motion. The user requests rich feedback, not idle decoration.
- Remove redundant renderer explanations, implementation jargon and repeated labels. Keep authored content and every protocol capability. Secondary map/scene controls belong in compact contextual toolbars rather than a wall of buttons.
- Unused controls are clutter. Reveal secondary tools on demand through an existing compact entry; table search starts collapsed, receives focus when opened, and clears its local filter when closed or dismissed with Escape. Do not leave an invisible filter active or override an authored external binding.
- Light glass must look bright in the actual native canvas: carry the scoped material through the shared surface instead of an old opaque token, retain readable ink, and use visible soft contact/ambient shadows and a restrained lit top edge. Hover, press and focus need perceptible short feedback. Preserve the existing alignment, useful density, semantic colors and working interactions; avoid idle light sweeps or a wholesale redesign.
- Review each of the 65 actual rendered components individually. Retain the strong diff/code treatments and map rendering; a populated canvas or a passing test does not establish visual quality.
- Material study: [Fluent 2](https://fluent2.microsoft.design/material) and [Apple materials](https://developer.apple.com/design/human-interface-guidelines/materials). Borrow their hierarchy and legibility principles, not their branding.

## Open-source and design references

- Zed: [GPUI](https://github.com/zed-industries/zed/tree/main/crates/gpui) is separate from editor and RPC/theme modules; do not borrow its interface composition.
- Lapce: [Floem frontend and lapce-proxy](https://docs.lapce.dev/development/architecture) separate drawing from files, plugins, and LSP/remote work. Protocol continuity is a meaningful concept; do not render a generic node diagram.
- Fyne: its [custom widget model](https://docs.fyne.io/extend/custom-widget/) separates state/behavior from drawing. Theme can change without changing interaction semantics.
- Gio: [immediate-mode architecture](https://gioui.org/doc/architecture) grounds feedback in a real event → state → layout/redraw loop.
- Visual study: Shiping Sheng's “From Letter to Gesture” and Kai Matthiesen's “Print Isn't Dead” (both 2025, [Typographic Posters](https://www.typographicposters.com/)). Study type-as-form and print registration, but invent new shapes and pacing for this project.

## Reason

The earlier poster's smooth C-loop was visually polished but generic and the stock title/image/feature-list hierarchy ignored the user's request for frontier graphic design. Keep this rejection as a constraint for future work.

## Current local delivery

The original tracing-table scene, registered drawings, stylus and workflow ribbon remain reusable assets. Adapt the saved scene when the composition changes. The campaign layout is editable in promo/poster.html; the drawn glyph contours and adapted scene are in promo/art/. Do not rebuild the completed asset library for a layout revision.

The 2026-11-29 continuation corrected goal 4, fixed clipping and overlapping text in the asset catalog, and completed the rebuild recipe. The user then rejected the poster's production credits, caveats and acceptance language. The poster copy has been rewritten around the project, a concrete workflow, the rewrite goals and the project URL; those rejected phrases are blocked at the drawing entry point. Export checks establish file and layout integrity only. The final image must be reviewed as a whole; passing checks does not establish effective promotion or user approval.
