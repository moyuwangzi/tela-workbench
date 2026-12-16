package web

import "net/http"

func (s *Server) downloadsList(*http.Request) (any, error) { return s.Downloads.Listing(), nil }

type downloadReq struct {
	URL    *string `json:"url"`
	Folder *string `json:"folder"`
}

func (s *Server) downloadsStart(r *http.Request) (any, error) {
	var req downloadReq
	if err := decode(r, &req); err != nil {
		return nil, err
	}
	if req.URL == nil {
		return nil, invalid("url 必填")
	}
	if n := len([]rune(*req.URL)); n < 8 || n > 2000 {
		return nil, invalid("url 长度要在 8 到 2000 之间")
	}
	folder := ""
	if req.Folder != nil {
		folder = *req.Folder
	}
	return s.Downloads.Start(r.Context(), *req.URL, folder)
}

func (s *Server) downloadsCancel(r *http.Request) (any, error) {
	return s.Downloads.Cancel(r.PathValue("tid"))
}

// downloadsTarget: POST /api/downloads/target {"to": "main" | "comfy"} — where new downloads go. The two
// folders have the same layout (diffusion_models/, loras/ …): only the root changes.
func (s *Server) downloadsTarget(r *http.Request) (any, error) {
	var req struct {
		To string `json:"to"`
	}
	if err := decode(r, &req); err != nil {
		return nil, err
	}
	switch req.To {
	case "main":
	case "comfy":
		if s.Cfg.ModelDirs().Comfy() == "" {
			return nil, invalid("还没有 ComfyUI 的模型文件夹：先在「模型文件夹」里选它")
		}
	default:
		return nil, invalid("to 只能是 main / comfy")
	}
	if err := s.Settings.SetDownloadToComfy(req.To == "comfy"); err != nil {
		return nil, err
	}
	s.forgetCheckup()
	return s.Downloads.Listing(), nil
}
