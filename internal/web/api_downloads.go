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
