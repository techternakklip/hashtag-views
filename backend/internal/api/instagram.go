package api

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"math"
	"mime"
	"net/http"
	"strconv"
	"time"

	"meta-hashtag-views/internal/domain"
	"meta-hashtag-views/internal/igdomain"
	"meta-hashtag-views/internal/service"
)

const maxIGStartRunBody = 4 << 10

type InstagramRuns struct {
	Wake         func()
	Stop         func(id int64)
	FinishSearch func(context.Context, int64) error
	Events       func(id int64) []service.IGRunEvent
	ActiveOwners func(id int64) []service.IGActiveOwner
	Unavailable  string
}

type igActiveOwnerPayload struct {
	Owner string `json:"owner"`
	Page  int    `json:"page"`
}

type igStartRunRequest struct {
	Hashtag string `json:"hashtag"`
}

type igRunIDResponse struct {
	ID int64 `json:"id"`
}

type igRunPayload struct {
	ID            int64   `json:"id"`
	Hashtag       string  `json:"hashtag"`
	Status        string  `json:"status"`
	StopReason    *string `json:"stopReason"`
	ErrorMessage  *string `json:"errorMessage"`
	Step          *string `json:"step"`
	OwnersDone    int     `json:"ownersDone"`
	OwnersTotal   int     `json:"ownersTotal"`
	OwnersSkipped int     `json:"ownersSkipped"`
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

type igRunEventPayload struct {
	At    string `json:"at"`
	Kind  string `json:"kind"`
	Owner string `json:"owner"`
	Reels int    `json:"reels"`
}

type igGatheredPayload struct {
	Views     int64          `json:"views"`
	Counted   int            `json:"counted"`
	New       int            `json:"new"`
	Refreshed int            `json:"refreshed"`
	LeftOut   map[string]int `json:"leftOut"`
}

type igTotalReelPayload struct {
	Code          string  `json:"code"`
	Permalink     string  `json:"permalink"`
	OwnerUsername string  `json:"ownerUsername"`
	Caption       string  `json:"caption"`
	TakenAt       string  `json:"takenAt"`
	Views         *int64  `json:"views"`
	CountedAt     *string `json:"countedAt"`
	Status        string  `json:"status"`
	CheckedAt     string  `json:"checkedAt"`
	New           bool    `json:"new"`
	SeenThisRun   bool    `json:"seenThisRun"`
}

type igTotalPayload struct {
	Hashtag    string               `json:"hashtag"`
	At         string               `json:"at"`
	TotalViews int64                `json:"totalViews"`
	Counted    int                  `json:"counted"`
	Stale      int                  `json:"stale"`
	LeftOut    map[string]int       `json:"leftOut"`
	Reels      []igTotalReelPayload `json:"reels"`
}

type igRunDetailResponse struct {
	Run          igRunPayload           `json:"run"`
	Gathered     *igGatheredPayload     `json:"gathered"`
	Total        *igTotalPayload        `json:"total"`
	Events       []igRunEventPayload    `json:"events"`
	ActiveOwners []igActiveOwnerPayload `json:"activeOwners"`
}

type igRunListResponse struct {
	Runs []igRunPayload `json:"runs"`
}

type igHashtagResponse struct {
	Hashtag   string          `json:"hashtag"`
	Total     *igTotalPayload `json:"total"`
	LastRun   *igRunPayload   `json:"lastRun"`
	ActiveRun *igRunPayload   `json:"activeRun"`
}

type igHistoryRunPayload struct {
	igRunPayload
	Found      int    `json:"found"`
	New        int    `json:"new"`
	Refreshed  int    `json:"refreshed"`
	Counted    int    `json:"counted"`
	ViewsRead  int64  `json:"viewsRead"`
	TotalAfter *int64 `json:"totalAfter"`
	ReelsAfter int    `json:"reelsAfter"`
	Gain       *int64 `json:"gain"`
}

type igHistoryResponse struct {
	Hashtag string                `json:"hashtag"`
	Runs    []igHistoryRunPayload `json:"runs"`
}

func (h *Handler) WithInstagram(ig InstagramRuns) *Handler {
	h.instagram = &ig
	return h
}

func (h *Handler) instagramReady(w http.ResponseWriter) bool {
	if !h.isPlatformEnabled(domain.PlatformInstagram) {
		writeError(w, http.StatusForbidden, "Platform Instagram belum tersedia.")
		return false
	}
	if h.instagram == nil {
		writeError(w, http.StatusServiceUnavailable, "Instagram belum disiapkan di server ini.")
		return false
	}
	return true
}

func (h *Handler) writeIGError(w http.ResponseWriter, err error) {
	switch service.IGErrorKindOf(err) {
	case service.IGBadRequest:
		writeError(w, http.StatusBadRequest, err.Error())
	case service.IGNotFound:
		writeError(w, http.StatusNotFound, err.Error())
	case service.IGConflict:
		writeError(w, http.StatusConflict, err.Error())
	case service.IGTooMany:
		writeError(w, http.StatusTooManyRequests, err.Error())
	default:
		h.logger.Error("instagram request failed", "error", err, "cause", errors.Unwrap(err))
		writeError(w, http.StatusInternalServerError, "Terjadi kesalahan di server. Coba lagi; kalau terulang, beri tahu developer.")
	}
}

func isJSONRequest(r *http.Request) bool {
	mediaType, _, err := mime.ParseMediaType(r.Header.Get("Content-Type"))
	return err == nil && mediaType == "application/json"
}

func (h *Handler) StartIGRun(w http.ResponseWriter, r *http.Request) {
	if !h.instagramReady(w) {
		return
	}
	if h.instagram.Unavailable != "" {
		writeError(w, http.StatusServiceUnavailable, h.instagram.Unavailable)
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
	if wait, ok := h.igStarts.take(at); !ok {
		seconds := int(math.Ceil(wait.Seconds()))
		w.Header().Set("Retry-After", strconv.Itoa(seconds))
		writeError(w, http.StatusTooManyRequests, fmt.Sprintf("Terlalu banyak run Instagram dimulai (paling banyak %d per menit). Coba lagi dalam %d detik.", igMaxStartsPerWindow, seconds))
		return
	}
	id, err := service.StartIGRun(r.Context(), h.repo, req.Hashtag, time.Now())
	if err != nil {
		h.igStarts.undo(at)
		h.writeIGError(w, err)
		return
	}
	if h.instagram.Wake != nil {
		h.instagram.Wake()
	}
	writeJSON(w, http.StatusAccepted, igRunIDResponse{ID: id})
}

func (h *Handler) StopIGRun(w http.ResponseWriter, r *http.Request) {
	if !h.instagramReady(w) {
		return
	}
	if !isJSONRequest(r) {
		writeError(w, http.StatusUnsupportedMediaType, "Isi permintaan harus JSON.")
		return
	}
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || id < 1 {
		writeError(w, http.StatusNotFound, "Run tidak ditemukan")
		return
	}
	running, err := service.StopIGRun(r.Context(), h.repo, id, time.Now())
	if err != nil {
		h.writeIGError(w, err)
		return
	}
	if running && h.instagram.Stop != nil {
		h.instagram.Stop(id)
	}
	writeJSON(w, http.StatusAccepted, igRunIDResponse{ID: id})
}

func (h *Handler) FinishIGSearch(w http.ResponseWriter, r *http.Request) {
	if !h.instagramReady(w) {
		return
	}
	if h.instagram.FinishSearch == nil {
		writeError(w, http.StatusServiceUnavailable, "Runner Instagram belum siap.")
		return
	}
	if !isJSONRequest(r) {
		writeError(w, http.StatusUnsupportedMediaType, "Isi permintaan harus JSON.")
		return
	}
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || id < 1 {
		writeError(w, http.StatusNotFound, "Run tidak ditemukan")
		return
	}
	if err := h.instagram.FinishSearch(r.Context(), id); err != nil {
		h.writeIGError(w, err)
		return
	}
	writeJSON(w, http.StatusAccepted, igRunIDResponse{ID: id})
}

func (h *Handler) ListIGRuns(w http.ResponseWriter, r *http.Request) {
	if !h.instagramReady(w) {
		return
	}
	runs, err := service.ListIGRuns(r.Context(), h.repo)
	if err != nil {
		h.writeIGError(w, err)
		return
	}
	res := igRunListResponse{Runs: make([]igRunPayload, 0, len(runs))}
	for _, run := range runs {
		res.Runs = append(res.Runs, igRunFrom(run))
	}
	writeJSON(w, http.StatusOK, res)
}

func (h *Handler) GetIGRun(w http.ResponseWriter, r *http.Request) {
	if !h.instagramReady(w) {
		return
	}
	id, err := strconv.ParseInt(r.PathValue("id"), 10, 64)
	if err != nil || id < 1 {
		writeError(w, http.StatusNotFound, "Run tidak ditemukan")
		return
	}
	detail, err := service.GetIGRun(r.Context(), h.repo, id)
	if err != nil {
		h.writeIGError(w, err)
		return
	}
	res := igRunDetailResponse{Run: igRunFrom(detail.Run), Events: []igRunEventPayload{}, ActiveOwners: []igActiveOwnerPayload{}}
	if h.instagram.Events != nil && detail.Run.Status == igdomain.RunRunning {
		for _, e := range h.instagram.Events(id) {
			res.Events = append(res.Events, igRunEventPayload{At: igTime(e.At), Kind: e.Kind, Owner: e.Owner, Reels: e.Reels})
		}
	}
	if h.instagram.ActiveOwners != nil && detail.Run.Status == igdomain.RunRunning {
		for _, o := range h.instagram.ActiveOwners(id) {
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
		res.Total = igTotalFrom(*detail.Total)
	}
	writeJSON(w, http.StatusOK, res)
}

func (h *Handler) GetIGHashtag(w http.ResponseWriter, r *http.Request) {
	if !h.instagramReady(w) {
		return
	}
	overview, err := service.GetIGHashtag(r.Context(), h.repo, r.PathValue("tag"), time.Now())
	if err != nil {
		h.writeIGError(w, err)
		return
	}
	res := igHashtagResponse{Hashtag: overview.Hashtag}
	if overview.Total != nil {
		res.Total = igTotalFrom(*overview.Total)
	}
	if overview.LastRun != nil {
		p := igRunFrom(*overview.LastRun)
		res.LastRun = &p
	}
	if overview.ActiveRun != nil {
		p := igRunFrom(*overview.ActiveRun)
		res.ActiveRun = &p
	}
	writeJSON(w, http.StatusOK, res)
}

func (h *Handler) GetIGHashtagHistory(w http.ResponseWriter, r *http.Request) {
	if !h.instagramReady(w) {
		return
	}
	history, err := service.GetIGHashtagHistory(r.Context(), h.repo, r.PathValue("tag"))
	if err != nil {
		h.writeIGError(w, err)
		return
	}
	res := igHistoryResponse{Hashtag: history.Hashtag, Runs: make([]igHistoryRunPayload, 0, len(history.Runs))}
	for _, run := range history.Runs {
		res.Runs = append(res.Runs, igHistoryRunPayload{
			igRunPayload: igRunFrom(run.Run), Found: run.Found, New: run.New, Refreshed: run.Refreshed, Counted: run.Counted,
			ViewsRead: run.ViewsRead, TotalAfter: run.TotalAfter, ReelsAfter: run.ReelsAfter, Gain: run.Gain,
		})
	}
	writeJSON(w, http.StatusOK, res)
}

func igRunFrom(run service.IGRun) igRunPayload {
	p := igRunPayload{
		ID: run.ID, Hashtag: run.Hashtag, Status: string(run.Status),
		StopReason: igOptional(string(run.StopReason)), ErrorMessage: igOptional(run.ErrorMessage), Step: igOptional(run.Step),
		OwnersDone: run.OwnersDone, OwnersTotal: run.OwnersTotal, OwnersSkipped: run.OwnersSkipped,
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

func igTotalFrom(t service.IGHashtagTotal) *igTotalPayload {
	p := &igTotalPayload{
		Hashtag: t.Hashtag, At: igTime(t.At), TotalViews: t.TotalViews, Counted: t.Counted, Stale: t.Stale,
		LeftOut: igStatusCounts(t.LeftOut), Reels: make([]igTotalReelPayload, 0, len(t.Reels)),
	}
	for _, r := range t.Reels {
		p.Reels = append(p.Reels, igTotalReelPayload{
			Code: r.Code, Permalink: igdomain.ReelPermalink(r.Code), OwnerUsername: r.OwnerUsername,
			Caption: r.Caption, TakenAt: igTime(r.TakenAt), Views: r.Views, CountedAt: igOptionalTime(r.CountedAt),
			Status: string(r.Status), CheckedAt: igTime(r.CheckedAt), New: r.New, SeenThisRun: r.SeenThisRun,
		})
	}
	return p
}

func igStatusCounts(m map[igdomain.ReelStatus]int) map[string]int {
	out := make(map[string]int, len(m))
	for status, n := range m {
		out[string(status)] = n
	}
	return out
}

func igOptional(s string) *string {
	if s == "" {
		return nil
	}
	return &s
}

func igTime(unix int64) string {
	return time.Unix(unix, 0).UTC().Format(time.RFC3339)
}

func igOptionalTime(unix int64) *string {
	if unix == 0 {
		return nil
	}
	s := igTime(unix)
	return &s
}
