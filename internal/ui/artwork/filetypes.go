package artwork

import (
	bundledassets "dsh-mygo/assets"
	"io/fs"
	"path"
	"strings"

	"github.com/egoist/mygo/ui"
)

// Official file-type artwork, rendered from the official FileTypeIcon component
// (packages/client/ui-primitives/src/FileTypeIcon.tsx) with the design
// platform's static category colors baked in.
var fileTypeArtwork = bundledassets.Files()

var codeFileArtwork = bundledassets.Files()

var fileTypeIcons = map[string]*ui.SVG{}
var codeFileIcons = map[string]*ui.SVG{}

// fileTypeIcon returns the official category glyph for a file name: the colored
// sheet with its type mark, at the requested edge.
func FileTypeIcon(c *ui.Context, name string, size float32) ui.Element {
	return FileTypeImage(c, ClassifyFileType(name), size)
}

// fileTypeImage returns one already-classified category sheet, including the
// colored folder glyph the tree uses for directories.
func FileTypeImage(c *ui.Context, kind string, size float32) ui.Element {
	loadCodeFileIcons()
	if len(fileTypeIcons) == 0 {
		loadFileTypeIcons()
	}
	if icon, ok := codeFileIcons[kind]; ok {
		return ui.Image(c, icon).Fit(ui.Contain).Size(size, size).Shrink(0)
	}
	icon := fileTypeIcons[kind]
	if icon == nil {
		icon = fileTypeIcons["other"]
	}
	if icon == nil {
		return ui.Box(c).Size(size, size).Shrink(0)
	}
	return ui.Image(c, icon).Fit(ui.Contain).Size(size, size).Shrink(0)
}

// FileTypeSVG returns the official category glyph for a painter that draws a
// chip icon itself: the code subtype sheet first, then the file type's, then
// the generic sheet. nil when the build bundles no artwork.
func FileTypeSVG(name string) *ui.SVG {
	loadCodeFileIcons()
	if len(fileTypeIcons) == 0 {
		loadFileTypeIcons()
	}
	kind := ClassifyFileType(name)
	if icon, ok := codeFileIcons[kind]; ok {
		return icon
	}
	if icon := fileTypeIcons[kind]; icon != nil {
		return icon
	}
	return fileTypeIcons["other"]
}

// SkillSVG returns the skill glyph for a painter that draws an inline chip's own
// icon; nil when the artwork is missing.
func SkillSVG() *ui.SVG { return IconSVG("skill-outline-regular") }

// iconCache keeps the official line glyphs a painter loads by name.
var iconCache = map[string]*ui.SVG{}

// IconSVG loads one official line glyph by asset name (without the .svg suffix)
// for a painter that draws an icon itself; nil when the asset is missing.
func IconSVG(name string) *ui.SVG {
	if name == "" {
		return nil
	}
	if svg, ok := iconCache[name]; ok {
		return svg
	}
	data, err := bundledassets.Files().ReadFile("official/" + name + ".svg")
	if err != nil {
		return nil
	}
	svg, err := ui.ParseSVG(data)
	if err != nil {
		return nil
	}
	iconCache[name] = svg
	return svg
}

func loadFileTypeIcons() {
	entries, err := fs.ReadDir(fileTypeArtwork, "official/filetypes")
	if err != nil {
		return
	}
	for _, entry := range entries {
		base, ok := strings.CutSuffix(entry.Name(), ".svg")
		if !ok {
			continue
		}
		data, err := fileTypeArtwork.ReadFile("official/filetypes/" + entry.Name())
		if err != nil {
			continue
		}
		icon, err := ui.ParseSVG(data)
		if err != nil {
			continue
		}
		fileTypeIcons[base] = icon
	}
}

// fileTypeExtensions mirrors FileTypeIcon.tsx's EXTENSION_TYPES. Code file
// subtypes collapse to the `code` sheet this build ships, and the detailed code
// types are classified before this table.
var fileTypeExtensions = map[string]string{
	// MyGo adds an archive sheet for compressed files and tar variants.
	"zip": "archive", "zipx": "archive", "7z": "archive", "rar": "archive", "tar": "archive",
	"gz": "archive", "gzip": "archive", "tgz": "archive", "bz2": "archive", "tbz": "archive",
	"tbz2": "archive", "xz": "archive", "txz": "archive", "zst": "archive", "tzst": "archive",
	"lz4": "archive", "lzma": "archive", "cab": "archive", "jar": "archive",
	"scss": "code", "sass": "code", "less": "code", "vue": "code", "svelte": "code",
	"astro": "code", "bat": "code", "cmd": "code",
	"ts": "code", "tsx": "code", "js": "code", "jsx": "code", "mjs": "code", "cjs": "code",
	"go": "code", "py": "code", "rb": "code", "rs": "code", "java": "code", "kt": "code",
	"c": "code", "h": "code", "cc": "code", "cpp": "code", "hpp": "code", "cs": "code",
	"php": "code", "swift": "code", "sh": "code", "ps1": "code", "sql": "code", "lua": "code",
	"toml": "code", "yaml": "code", "yml": "code", "json": "code", "xml": "code", "css": "code",
	"csv": "excel", "tsv": "excel",
	"xlsm": "excel", "xlsb": "excel", "xlt": "excel", "xltx": "excel", "xltm": "excel",
	"ods": "excel", "ots": "excel", "fods": "excel", "numbers": "excel",
	"html": "html", "htm": "html",
	"png": "image", "jpg": "image", "jpeg": "image", "gif": "image", "svg": "image",
	"webp": "image", "avif": "image", "bmp": "image", "ico": "image", "tif": "image",
	"tiff": "image", "heic": "image", "heif": "image",
	"md": "markdown", "mdx": "markdown", "markdown": "markdown",
	"pdf": "pdf",
	"ppt": "ppt", "pptx": "ppt", "key": "ppt",
	"mp4": "video", "mov": "video", "m4v": "video", "webm": "video", "mkv": "video",
	"avi": "video", "mpg": "video", "mpeg": "video",
	"doc": "word", "docx": "word", "rtf": "word", "odt": "word", "pages": "word",
}

// fileTypeNames mirrors FileTypeIcon.tsx's NAME_TYPES.
var fileTypeNames = map[string]string{
	"changelog": "markdown", "contributing": "markdown", "readme": "markdown",
}

// codeFileTypeNames mirrors code-file-types.ts FILE_NAME_TYPES: exact basenames
// whose detailed code glyph outranks both the name and extension tables.
var codeFileTypeNames = map[string]string{
	".bash_profile": "shell", ".bashrc": "shell", ".env": "env",
	".gitattributes": "git", ".gitconfig": "git", ".gitignore": "git",
	".gitmodules": "git", ".mailmap": "git", ".profile": "shell",
	".zprofile": "shell", ".zshrc": "shell",
	"bsdmakefile": "makefile", "cmakelists.txt": "cmake", "commit_editmsg": "git",
	"compose.yaml": "docker", "compose.yml": "docker",
	"docker-compose.yaml": "docker", "docker-compose.yml": "docker",
	"dockerfile": "docker", "gemfile": "ruby", "gnumakefile": "makefile",
	"guardfile": "ruby", "makefile": "makefile", "npm-shrinkwrap.json": "node",
	"package.json": "node", "package-lock.json": "node", "podfile": "ruby",
	"rakefile": "ruby",
}

// codeFileTypePrefixes and codeFileTypeSuffixes mirror FILE_NAME_PREFIX_TYPES
// and FILE_NAME_SUFFIX_TYPES.
var codeFileTypePrefixes = []struct{ prefix, kind string }{
	{"dockerfile.", "docker"}, {".env.", "env"},
}

var codeFileTypeSuffixes = []struct{ suffix, kind string }{
	{".component.ts", "angular"}, {".component.html", "angular"},
	{".directive.ts", "angular"}, {".service.ts", "angular"},
	{".module.ts", "angular"}, {".pipe.ts", "angular"},
	{".guard.ts", "angular"}, {".interceptor.ts", "angular"},
	{".dockerfile", "docker"},
}

// classifyCodeFileName is classifyCodeFileType's name rules
// (code-file-types.ts:66-112): exact basename, then prefix, then compound suffix.
func classifyCodeFileName(base string) (string, bool) {
	if kind, ok := codeFileTypeNames[base]; ok {
		return kind, true
	}
	for _, rule := range codeFileTypePrefixes {
		if strings.HasPrefix(base, rule.prefix) {
			return rule.kind, true
		}
	}
	for _, rule := range codeFileTypeSuffixes {
		if strings.HasSuffix(base, rule.suffix) {
			return rule.kind, true
		}
	}
	return "", false
}

// classifyFileType matches FileTypeIcon.tsx's classifyFileType: code filename
// rules first, then the NAME_TYPES table, then the extension tables, falling
// back to the muted other sheet (FileTypeIcon.tsx:138-148, code-file-types.ts:322-340).
func ClassifyFileType(name string) string {
	base := strings.ToLower(path.Base(strings.ReplaceAll(name, "\\", "/")))
	extension := ""
	if dot := strings.LastIndex(base, "."); dot >= 0 {
		extension = base[dot+1:]
	}
	if kind, ok := classifyCodeFileName(base); ok {
		return kind
	}
	if kind, ok := codeFileExtensions[extension]; ok {
		return kind
	}
	if kind, ok := fileTypeNames[base]; ok {
		return kind
	}
	if kind, ok := fileTypeExtensions[extension]; ok {
		return kind
	}
	return "other"
}

// loadCodeFileIcons loads the official CodeFileIcon artwork: the brand-colored
// square glyphs for the 48 detailed code types.
func loadCodeFileIcons() {
	if len(codeFileIcons) != 0 {
		return
	}
	entries, err := fs.ReadDir(codeFileArtwork, "official/codefiletypes")
	if err != nil {
		return
	}
	for _, entry := range entries {
		base, ok := strings.CutSuffix(entry.Name(), ".svg")
		if !ok {
			continue
		}
		data, err := codeFileArtwork.ReadFile("official/codefiletypes/" + entry.Name())
		if err != nil {
			continue
		}
		icon, err := ui.ParseSVG(data)
		if err != nil {
			continue
		}
		codeFileIcons[base] = icon
	}
}
