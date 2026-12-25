package app

// changedFilesStatus is shared by the conversation card and Review tab. A Host
// announcement is authoritative even while its summary is pending, missing, or
// failed; only a confirmed absence of an announcement enables tool-diff rows.
type changedFilesStatus string

const (
	changedFilesLoading changedFilesStatus = "loading"
	changedFilesMissing changedFilesStatus = "missing"
	changedFilesError   changedFilesStatus = "error"
	changedFilesDone    changedFilesStatus = "done"
)

// changedFilesView is the common card/Review projection. Host totals are kept
// separately from the capped files slice returned by the Host summary API.
type changedFilesView struct {
	files                 []changedFile
	total, added, deleted int
	status                changedFilesStatus
	seq                   int64
}

// reviewChangedFilesView resolves one Turn's rows using the Host summary first,
// and recorded tool diffs only when no workspace/changes announcement exists.
func (a *desktop) reviewChangedFilesView(turn int) changedFilesView {
	if view, handled := a.turnSubmissionChanges(turn); handled {
		return view
	}
	files := a.turnChangedFiles(turn)
	view := changedFilesView{files: files, total: len(files), status: changedFilesDone}
	for _, file := range files {
		view.added += file.added
		view.deleted += file.removed
	}
	return view
}
