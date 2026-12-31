package web

import "net/http"

func (s *Server) routes(mux *http.ServeMux) {
	mux.HandleFunc("GET /{$}", s.index)
	mux.HandleFunc("GET /static/{path...}", s.static)
	mux.HandleFunc("GET /files/outputs/{path...}", serveDir(s.Cfg.Outputs, false))
	mux.HandleFunc("GET /files/uploads/{path...}", serveDir(s.Cfg.Uploads, false))
	mux.HandleFunc("GET /files/derived/{path...}", serveDir(s.Cfg.Derived, false))

	// status, recipes, engine
	mux.HandleFunc("GET /api/status", s.api(s.status))
	mux.HandleFunc("GET /api/recipes", s.api(s.recipes))
	mux.HandleFunc("GET /api/skills", s.api(s.skills))
	mux.HandleFunc("GET /api/engine", s.api(s.engineInfo))
	mux.HandleFunc("POST /api/engine", s.api(s.engineControl))

	// uploads and 素材
	mux.HandleFunc("PUT /api/chunks/{cid}", s.api(s.uploadChunk))
	mux.HandleFunc("POST /api/upload", s.api(s.upload))
	mux.HandleFunc("GET /api/uploads", s.api(s.uploadsList))
	mux.HandleFunc("POST /api/uploads/delete", s.api(s.uploadsDeleteMany))
	mux.HandleFunc("GET /api/uploads/zip", s.uploadsZip)
	mux.HandleFunc("DELETE /api/uploads/{name}", s.api(s.uploadsDelete))
	mux.HandleFunc("GET /api/media", s.api(s.mediaInfo))
	mux.HandleFunc("POST /api/masks", s.api(s.saveMask))

	// jobs
	mux.HandleFunc("POST /api/jobs", s.api(s.createJob))
	mux.HandleFunc("GET /api/jobs", s.listJobs)
	mux.HandleFunc("POST /api/jobs/delete", s.api(s.deleteJobs))
	mux.HandleFunc("GET /api/jobs/zip", s.jobsZip)
	mux.HandleFunc("POST /api/jobs/{jid}/refine", s.api(s.refine))
	mux.HandleFunc("POST /api/jobs/{jid}/upscale", s.api(s.upscale))
	mux.HandleFunc("POST /api/jobs/{jid}/cancel", s.api(s.cancelJob))
	mux.HandleFunc("POST /api/jobs/{jid}/star", s.api(s.starJob))
	mux.HandleFunc("DELETE /api/jobs/{jid}", s.api(s.deleteJob))
	mux.HandleFunc("GET /api/jobs/{jid}/frame/{which}", s.jobFrame)
	mux.HandleFunc("GET /api/jobs/{jid}/preview", s.jobLive)
	mux.HandleFunc("POST /api/jobs/{jid}/frame/{which}/save", s.api(s.jobFrameSave))
	mux.HandleFunc("POST /api/frame-edit", s.api(s.frameEdit))

	// the prompt AI: short tasks the page polls
	mux.HandleFunc("GET /api/tasks/{tid}", s.api(s.task))
	mux.HandleFunc("GET /api/llm/status", s.api(s.llmStatus))
	mux.HandleFunc("GET /api/llm/effort", s.api(s.llmEffort))
	mux.HandleFunc("GET /api/tuning/{recipe}", s.api(s.tuning))
	mux.HandleFunc("POST /api/prompt", s.api(s.makePrompt))
	mux.HandleFunc("POST /api/translate", s.api(s.translate))
	mux.HandleFunc("POST /api/cards/analyze", s.api(s.cardAnalyze))
	mux.HandleFunc("POST /api/settings/llm/models", s.api(s.llmModels))

	// films
	mux.HandleFunc("GET /api/projects", s.api(s.projects))
	mux.HandleFunc("POST /api/projects", s.api(s.projectNew))
	mux.HandleFunc("GET /api/projects/{pid}", s.api(s.projectGet))
	mux.HandleFunc("PUT /api/projects/{pid}", s.api(s.projectPut))
	mux.HandleFunc("DELETE /api/projects/{pid}", s.api(s.projectDelete))
	mux.HandleFunc("GET /api/projects/{pid}/export", s.projectExport)
	mux.HandleFunc("POST /api/projects/import", s.api(s.projectImport))
	mux.HandleFunc("POST /api/projects/{pid}/look", s.api(s.projectLook))
	mux.HandleFunc("POST /api/projects/{pid}/split", s.api(s.projectSplit))
	mux.HandleFunc("POST /api/projects/{pid}/shots/{sid}/prompt", s.api(s.shotPrompt))
	mux.HandleFunc("POST /api/projects/{pid}/shots/{sid}/import", s.api(s.shotImport))
	mux.HandleFunc("POST /api/projects/{pid}/shots/{sid}/keyframe", s.api(s.shotKeyframe))
	mux.HandleFunc("POST /api/projects/{pid}/shots/{sid}/dub", s.api(s.shotDub))
	mux.HandleFunc("POST /api/projects/{pid}/render", s.api(s.projectRender))
	mux.HandleFunc("POST /api/projects/{pid}/finish", s.api(s.projectFinish))
	mux.HandleFunc("POST /api/projects/{pid}/assemble", s.api(s.projectAssemble))

	// 资料库
	mux.HandleFunc("GET /api/library", s.api(s.libraryAll))
	mux.HandleFunc("POST /api/library/{kind}", s.api(s.libraryCreate))
	mux.HandleFunc("PUT /api/library/{kind}/{eid}", s.api(s.librarySave))
	mux.HandleFunc("POST /api/library/{kind}/order", s.api(s.libraryOrder))
	mux.HandleFunc("DELETE /api/library/{kind}/{eid}", s.api(s.libraryDelete))
	mux.HandleFunc("GET /api/library/{kind}/export", s.libraryExport)
	mux.HandleFunc("POST /api/library/import", s.api(s.libraryImport))

	// 下载模型
	mux.HandleFunc("GET /api/downloads", s.api(s.downloadsList))
	mux.HandleFunc("POST /api/downloads", s.api(s.downloadsStart))
	mux.HandleFunc("POST /api/downloads/target", s.api(s.downloadsTarget))
	mux.HandleFunc("POST /api/downloads/tokens", s.api(s.downloadsTokens))
	mux.HandleFunc("DELETE /api/downloads/{tid}", s.api(s.downloadsCancel))

	// 更新
	mux.HandleFunc("GET /api/update", s.api(s.updateInfo))
	mux.HandleFunc("POST /api/update", s.api(s.updateAction))

	// 体检
	mux.HandleFunc("GET /api/checkup", s.api(s.checkupReport))
	mux.HandleFunc("POST /api/checkup/fix", s.api(s.checkupFix))
	mux.HandleFunc("GET /api/checkup/diagnostics", s.checkupDiagnostics)

	// settings
	mux.HandleFunc("GET /api/settings", s.api(s.getSettings))
	mux.HandleFunc("GET /api/access", s.api(s.access))
	mux.HandleFunc("GET /api/settings/models", s.api(s.modelDirs))
	mux.HandleFunc("POST /api/settings/models", s.api(s.saveModelDirs))
	mux.HandleFunc("GET /api/fs/dirs", s.api(s.browseDirs))
	mux.HandleFunc("GET /api/settings/speed", s.api(s.speedGet))
	mux.HandleFunc("POST /api/settings/speed", s.api(s.speedSave))
	mux.HandleFunc("GET /api/settings/outputs", s.api(s.outputsGet))
	mux.HandleFunc("POST /api/settings/outputs/plan", s.api(s.outputsPlan))
	mux.HandleFunc("POST /api/settings/outputs", s.api(s.outputsMoveStart))
	mux.HandleFunc("POST /api/settings/llm", s.api(s.saveLLM))
	mux.HandleFunc("POST /api/settings/llm/{pid}/activate", s.api(s.activateLLM))
	mux.HandleFunc("DELETE /api/settings/llm/{pid}", s.api(s.deleteLLM))
}
