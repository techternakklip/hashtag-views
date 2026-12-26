package api

import (
	"context"
	"encoding/json"
	"fmt"
	"math"
	"net/http"
	"strconv"
	"time"

	"meta-hashtag-views/internal/domain"
	"meta-hashtag-views/internal/igdomain"
	"meta-hashtag-views/internal/service"
)

type FacebookRuns struct {
	Wake         func()
	Stop         func(id int64)
	FinishSearch func(context.Context, int64) error
	Events       func(id int64) []service.FBRunEvent
	ActiveOwners func(id int64) []service.FBActiveOwner
	Unavailable  string
}

type fbRunPayload struct {
	ID            int64   `json:"id"`
	Hashtag       string  `json:"hashtag"`
	Status        string  `json:"status"`
	StopReason    *string `json:"stopReason"`
	ErrorMessage  *string `json:"errorMessage"`
	Step          *string `json:"step"`
	OwnersDone    int     `json:"ownersDone"`
	OwnersTotal   int     `json:"ownersTotal"`
	ReelsFound    int     `json:"reelsFound"`
	ReelsRead     int     `json:"reelsRead"`
	SearchPages   int     `json:"searchPages"`
	RequestsSent  int     `json:"requestsSent"`
	QueuePosition *int    `json:"queuePosition"`
	CurrentOwner  *string `json:"currentOwner"`
	Page          int     `json:"page"`
	StopRequested bool    `json:"stopRequested"`
	CreatedAt     string  `json:"createdAt"`
	StartedAt     *string `json:"startedAt"`
	SearchedAt    *string `json:"searchedAt"`
	ProgressAt    *string `json:"progressAt"`
	FinishedAt    *string `json:"finishedAt"`
}

type fbRunEventPayload struct {
	At      string `json:"at"`
	Kind    string `json:"kind"`
	OwnerID string `json:"ownerId"`
	Owner   string `json:"owner"`
	Reels   int    `json:"reels"`
}

type fbTotalReelPayload struct {
	VideoID     string  `json:"videoId"`
	Permalink   string  `json:"permalink"`
	OwnerID     string  `json:"ownerId"`
	OwnerName   string  `json:"ownerName"`
	Caption     string  `json:"caption"`
	PostedAt    string  `json:"postedAt"`
	Views       *int64  `json:"views"`
	ViewsLabel  *string `json:"viewsLabel"`
	CountedAt   *string `json:"countedAt"`
	Status      string  `json:"status"`
	CheckedAt   string  `json:"checkedAt"`
	New         bool    `json:"new"`
	SeenThisRun bool    `json:"seenThisRun"`
}

type fbTotalPayload struct {
	Hashtag    string               `json:"hashtag"`
	At         string               `json:"at"`
	TotalViews int64                `json:"totalViews"`
	Rounded    bool                 `json:"rounded"`
	Counted    int                  `json:"counted"`
	Stale      int                  `json:"stale"`
	LeftOut    map[string]int       `json:"leftOut"`
	Reels      []fbTotalReelPayload `json:"reels"`
}

type fbRunDetailResponse struct {
	Run          fbRunPayload           `json:"run"`
	Gathered     *igGatheredPayload     `json:"gathered"`
	Total        *fbTotalPayload        `json:"total"`
	Events       []fbRunEventPayload    `json:"events"`
	ActiveOwners []igActiveOwnerPayload `json:"activeOwners"`
}

type fbRunListResponse struct {
	Runs []fbRunPayload `json:"runs"`
}

type fbHashtagResponse struct {
	Hashtag   string          `json:"hashtag"`
	Total     *fbTotalPayload `json:"total"`
	LastRun   *fbRunPayload   `json:"lastRun"`
	ActiveRun *fbRunPayload   `json:"activeRun"`
}

type fbHistoryRunPayload struct {
	fbRunPayload
	Found      int    `json:"found"`
	New        int    `json:"new"`
	Refreshed  int    `json:"refreshed"`
	Counted    int    `json:"counted"`
	ViewsRead  int64  `json:"viewsRead"`
	TotalAfter *int64 `json:"totalAfter"`
	ReelsAfter int    `json:"reelsAfter"`
	Gain       *int64 `json:"gain"`
}

type fbHistoryResponse struct {
	Hashtag string                `json:"hashtag"`
	Runs    []fbHistoryRunPayload `json:"runs"`
}

func (h *Handler) WithFacebook(fb FacebookRuns) *Handler {
	h.facebook = &fb
	return h
}

func (h *Handler) facebookReady(w http.ResponseWriter) bool {
	if !h.isPlatformEnabled(domain.PlatformFacebook) {
		writeError(w, http.StatusForbidden, "Platform Facebook belum tersedia.")
		return false
	}
	if h.facebook == nil {
		writeError(w, http.StatusServiceUnavailable, "Facebook belum disiapkan di server ini.")
		return false
	}
	return true
}

func fbRunID(w http.ResponseWriter, r *http.Request) (int64, bool) {
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || id < 1 {
		writeError(w, http.StatusNotFound, "Run tidak ditemukan")
		return 0, false
	}
	return id, true
}

func (h *Handler) StartFBRun(w http.ResponseWriter, r *http.Request) {
	if !h.facebookReady(w) {
		return
	}
	if h.facebook.Unavailable != "" {
		writeError(w, http.StatusServiceUnavailable, h.facebook.Unavailable)
		return
	}
	if !isJSONRequest(r) {
		writeError(w, http.StatusUnsupportedMediaType, "Isi permintaan harus JSON.")
		return
	}
	var req igStartRunRequest
	dec := json.NewDecoder(http.MaxBytesReader(w, r.Body, maxIGStartRunBody))
	dec.DisallowUnknownFields()
	if err := dec.Decode(&req); err != nil {
		writeError(w, http.StatusBadRequest, "Isi permintaan tidak bisa dibaca.")
		return
	}
	at := h.nowFn()
	if wait, ok := h.fbStarts.take(at); !ok {
		seconds := int(math.Ceil(wait.Seconds()))
		w.Header().Set("Retry-After", strconv.Itoa(seconds))
		writeError(w, http.StatusTooManyRequests, fmt.Sprintf("Terlalu banyak run Facebook dimulai (paling banyak %d per menit). Coba lagi dalam %d detik.", igMaxStartsPerWindow, seconds))
		return
	}
	id, err := service.StartFBRun(r.Context(), h.repo, req.Hashtag, time.Now())
	if err != nil {
		h.fbStarts.undo(at)
		h.writeIGError(w, err)
		return
	}
	if h.facebook.Wake != nil {
		h.facebook.Wake()
	}
	writeJSON(w, http.StatusAccepted, igRunIDResponse{ID: id})
}

func (h *Handler) StopFBRun(w http.ResponseWriter, r *http.Request) {
	if !h.facebookReady(w) {
		return
	}
	if !isJSONRequest(r) {
		writeError(w, http.StatusUnsupportedMediaType, "Isi permintaan harus JSON.")
		return
	}
	id, ok := fbRunID(w, r)
	if !ok {
		return
	}
	running, err := service.StopFBRun(r.Context(), h.repo, id, time.Now())
	if err != nil {
		h.writeIGError(w, err)
		return
	}
	if running && h.facebook.Stop != nil {
		h.facebook.Stop(id)
	}
	writeJSON(w, http.StatusAccepted, igRunIDResponse{ID: id})
}

func (h *Handler) FinishFBSearch(w http.ResponseWriter, r *http.Request) {
	if !h.facebookReady(w) {
		return
	}
	if h.facebook.FinishSearch == nil {
		writeError(w, http.StatusServiceUnavailable, "Runner Facebook belum siap.")
		return
	}
	if !isJSONRequest(r) {
		writeError(w, http.StatusUnsupportedMediaType, "Isi permintaan harus JSON.")
		return
	}
	id, ok := fbRunID(w, r)
	if !ok {
		return
	}
	if err := h.facebook.FinishSearch(r.Context(), id); err != nil {
		h.writeIGError(w, err)
		return
	}
	writeJSON(w, http.StatusAccepted, igRunIDResponse{ID: id})
}

func (h *Handler) ListFBRuns(w http.ResponseWriter, r *http.Request) {
	if !h.facebookReady(w) {
		return
	}
	runs, err := service.ListFBRuns(r.Context(), h.repo)
	if err != nil {
		h.writeIGError(w, err)
		return
	}
	res := fbRunListResponse{Runs: make([]fbRunPayload, 0, len(runs))}
	for _, run := range runs {
		res.Runs = append(res.Runs, fbRunFrom(run))
	}
	writeJSON(w, http.StatusOK, res)
}

func (h *Handler) GetFBRun(w http.ResponseWriter, r *http.Request) {
	if !h.facebookReady(w) {
		return
	}
	id, ok := fbRunID(w, r)
	if !ok {
		return
	}
	detail, err := service.GetFBRun(r.Context(), h.repo, id)
	if err != nil {
		h.writeIGError(w, err)
		return
	}
	res := fbRunDetailResponse{Run: fbRunFrom(detail.Run), Events: []fbRunEventPayload{}, ActiveOwners: []igActiveOwnerPayload{}}
	if h.facebook.Events != nil && detail.Run.Status == igdomain.RunRunning {
		for _, e := range h.facebook.Events(id) {
			res.Events = append(res.Events, fbRunEventPayload{At: igTime(e.At), Kind: e.Kind, OwnerID: e.OwnerID, Owner: e.Owner, Reels: e.Reels})
		}
	}
	if h.facebook.ActiveOwners != nil && detail.Run.Status == igdomain.RunRunning {
		for _, o := range h.facebook.ActiveOwners(id) {
			res.ActiveOwners = append(res.ActiveOwners, igActiveOwnerPayload{Owner: o.Owner, Page: o.Page})
		}
	}
	if detail.Run.Status == igdomain.RunSucceeded || detail.Run.Status == igdomain.RunStopped {
		res.Gathered = &igGatheredPayload{
			Views: detail.Gathered.Views, Counted: detail.Gathered.Counted, New: detail.Gathered.New,
			Refreshed: detail.Gathered.Refreshed, LeftOut: igStatusCounts(detail.Gathered.LeftOut),
		}
	}
	if detail.Total != nil {
		res.Total = fbTotalFrom(*detail.Total)
	}
	writeJSON(w, http.StatusOK, res)
}

func (h *Handler) GetFBHashtag(w http.ResponseWriter, r *http.Request) {
	if !h.facebookReady(w) {
		return
	}
	overview, err := service.GetFBHashtag(r.Context(), h.repo, r.PathValue("tag"), time.Now())
	if err != nil {
		h.writeIGError(w, err)
		return
	}
	res := fbHashtagResponse{Hashtag: overview.Hashtag}
	if overview.Total != nil {
		res.Total = fbTotalFrom(*overview.Total)
	}
	if overview.LastRun != nil {
		p := fbRunFrom(*overview.LastRun)
		res.LastRun = &p
	}
	if overview.ActiveRun != nil {
		p := fbRunFrom(*overview.ActiveRun)
		res.ActiveRun = &p
	}
	writeJSON(w, http.StatusOK, res)
}

func (h *Handler) GetFBHashtagHistory(w http.ResponseWriter, r *http.Request) {
	if !h.facebookReady(w) {
		return
	}
	history, err := service.GetFBHashtagHistory(r.Context(), h.repo, r.PathValue("tag"))
	if err != nil {
		h.writeIGError(w, err)
		return
	}
	res := fbHistoryResponse{Hashtag: history.Hashtag, Runs: make([]fbHistoryRunPayload, 0, len(history.Runs))}
	for _, run := range history.Runs {
		res.Runs = append(res.Runs, fbHistoryRunPayload{
			fbRunPayload: fbRunFrom(run.Run), Found: run.Found, New: run.New, Refreshed: run.Refreshed, Counted: run.Counted,
			ViewsRead: run.ViewsRead, TotalAfter: run.TotalAfter, ReelsAfter: run.ReelsAfter, Gain: run.Gain,
		})
	}
	writeJSON(w, http.StatusOK, res)
}

func fbRunFrom(run service.FBRun) fbRunPayload {
	p := fbRunPayload{
		ID: run.ID, Hashtag: run.Hashtag, Status: string(run.Status),
		StopReason: igOptional(string(run.StopReason)), ErrorMessage: igOptional(run.ErrorMessage), Step: igOptional(run.Step),
		OwnersDone: run.OwnersDone, OwnersTotal: run.OwnersTotal,
		ReelsFound: run.ReelsFound, ReelsRead: run.ReelsRead, SearchPages: run.SearchPages, RequestsSent: run.RequestsSent,
		CurrentOwner: igOptional(run.CurrentOwner), Page: run.Page, StopRequested: run.StopRequested,
		CreatedAt: igTime(run.CreatedAt), StartedAt: igOptionalTime(run.StartedAt), SearchedAt: igOptionalTime(run.SearchedAt),
		ProgressAt: igOptionalTime(run.ProgressAt), FinishedAt: igOptionalTime(run.FinishedAt),
	}
	if run.QueuePosition > 0 {
		p.QueuePosition = &run.QueuePosition
	}
	return p
}

func fbPermalink(videoID, stored string) string {
	return igdomain.FBReelPermalink(videoID, stored)
}

func fbTotalFrom(t service.FBHashtagTotal) *fbTotalPayload {
	p := &fbTotalPayload{
		Hashtag: t.Hashtag, At: igTime(t.At), TotalViews: t.TotalViews, Rounded: true, Counted: t.Counted, Stale: t.Stale,
		LeftOut: igStatusCounts(t.LeftOut), Reels: make([]fbTotalReelPayload, 0, len(t.Reels)),
	}
	for _, r := range t.Reels {
		p.Reels = append(p.Reels, fbTotalReelPayload{
			VideoID: r.VideoID, Permalink: fbPermalink(r.VideoID, r.Permalink), OwnerID: r.OwnerID, OwnerName: r.OwnerName,
			Caption: r.Caption, PostedAt: igTime(r.PostedAt), Views: r.Views, ViewsLabel: igOptional(r.Label),
			CountedAt: igOptionalTime(r.CountedAt), Status: string(r.Status), CheckedAt: igTime(r.CheckedAt),
			New: r.New, SeenThisRun: r.SeenThisRun,
		})
	}
	return p
}
