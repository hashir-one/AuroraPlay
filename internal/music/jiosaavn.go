package music

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"math/rand/v2"
	"net/http"
	"net/url"
	"strconv"
	"strings"
	"sync"
	"time"
)

const (
	defaultJioSaavnBaseURL = "https://www.jiosaavn.com/api.php"
	maxUpstreamBodyBytes   = 5 << 20
	browseCacheTTL         = 15 * time.Minute
)

var (
	// ErrUpstreamUnavailable indicates the upstream catalog endpoint returned an HTTP or network error.
	ErrUpstreamUnavailable = errors.New("upstream catalog unavailable")

	desktopUserAgents = []string{
		"Mozilla/5.0 (Windows NT 10.0; Win64; x64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/134.0.0.0 Safari/537.36",
		"Mozilla/5.0 (Macintosh; Intel Mac OS X 10_15_7) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/134.0.0.0 Safari/537.36",
		"Mozilla/5.0 (Windows NT 10.0; Win64; x64; rv:136.0) Gecko/20100101 Firefox/136.0",
		"Mozilla/5.0 (X11; Linux x86_64) AppleWebKit/537.36 (KHTML, like Gecko) Chrome/133.0.0.0 Safari/537.36",
	}

	androidUserAgents = []string{
		"okhttp/4.10.0",
		"okhttp/4.9.0",
		"JioSaavn/6.11.1 (Android; 10; Mobile)",
		"JioSaavn/6.8.2 (Android; 9; Mobile)",
	}
)

// JioSaavnProvider implements CatalogProvider natively in Go against JioSaavn's API.
type JioSaavnProvider struct {
	baseURL    string
	httpClient *http.Client
	browseMu   sync.RWMutex
	browseAt   time.Time
	browseData *BrowseModules
}

// NewJioSaavnProvider creates a JioSaavn CatalogProvider. Pass empty baseURL for production default.
func NewJioSaavnProvider(baseURL string, client *http.Client) *JioSaavnProvider {
	if strings.TrimSpace(baseURL) == "" {
		baseURL = defaultJioSaavnBaseURL
	}
	if client == nil {
		client = &http.Client{Timeout: 12 * time.Second}
	}
	return &JioSaavnProvider{
		baseURL:    baseURL,
		httpClient: client,
	}
}

func (p *JioSaavnProvider) doCall(ctx context.Context, endpoint, ctxMode string, params map[string]string, dst any) error {
	u, err := url.Parse(p.baseURL)
	if err != nil {
		return err
	}
	q := u.Query()
	q.Set("__call", endpoint)
	q.Set("_format", "json")
	q.Set("_marker", "0")
	q.Set("api_version", "4")
	if ctxMode == "" {
		ctxMode = "android"
	}
	q.Set("ctx", ctxMode)
	for k, v := range params {
		q.Set(k, v)
	}
	u.RawQuery = q.Encode()

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, u.String(), nil)
	if err != nil {
		return err
	}
	ua := desktopUserAgents[rand.IntN(len(desktopUserAgents))]
	if ctxMode == "android" {
		ua = androidUserAgents[rand.IntN(len(androidUserAgents))]
	}
	req.Header.Set("User-Agent", ua)
	req.Header.Set("Accept", "application/json")
	req.Header.Set("Accept-Language", "en-US,en;q=0.9,hi;q=0.8")
	req.Header.Set("Cookie", "L=english%2Chindi%2Cpunjabi%2Ctamil%2Ctelugu%2Cmarathi%2Cgujarati%2Cbengali%2Ckanada%2Cbhojpuri%2Cmalayalam%2Curdu%2Charyanvi%2Crajasthani%2Codia%2Cassamese%2Cinstrumental%2Cportuguese%2Cspanish%2Cfrench%2Cgerman%2Ckorean%2Cjapanese%2Cchinese%2Carabic%2Cturkish%2Citalian%2Crussian%2Cdutch%2Cunknown")

	resp, err := p.httpClient.Do(req)
	if err != nil {
		return fmt.Errorf("%w: %v", ErrUpstreamUnavailable, err)
	}
	defer resp.Body.Close()
	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return fmt.Errorf("%w: status %d", ErrUpstreamUnavailable, resp.StatusCode)
	}
	body, err := io.ReadAll(io.LimitReader(resp.Body, maxUpstreamBodyBytes+1))
	if err != nil {
		return err
	}
	if len(body) > maxUpstreamBodyBytes {
		return errors.New("upstream response exceeded 5MB limit")
	}
	if err := json.Unmarshal(body, dst); err != nil {
		return fmt.Errorf("decode jiosaavn json: %w", err)
	}
	return nil
}

// --- Tolerant JioSaavn JSON structures ---

type flexStr string

func (f *flexStr) UnmarshalJSON(data []byte) error {
	s := strings.TrimSpace(string(data))
	if s == "" || s == "null" {
		*f = ""
		return nil
	}
	if s[0] == '"' {
		var str string
		if err := json.Unmarshal(data, &str); err != nil {
			*f = ""
			return nil
		}
		*f = flexStr(str)
		return nil
	}
	*f = flexStr(s)
	return nil
}

func (f flexStr) String() string { return string(f) }

func (f flexStr) Int() int {
	v, _ := strconv.Atoi(strings.TrimSpace(string(f)))
	return v
}

func (f flexStr) Int64() int64 {
	v, _ := strconv.ParseInt(strings.TrimSpace(string(f)), 10, 64)
	return v
}

type rawArtistMapEntry struct {
	ID       flexStr `json:"id"`
	Name     flexStr `json:"name"`
	Role     flexStr `json:"role"`
	Image    flexStr `json:"image"`
	ImageURL flexStr `json:"image_url"`
	Type     flexStr `json:"type"`
	PermaURL flexStr `json:"perma_url"`
}

type rawSong struct {
	ID              flexStr `json:"id"`
	Title           flexStr `json:"title"`
	Song            flexStr `json:"song"`
	Subtitle        flexStr `json:"subtitle"`
	Type            flexStr `json:"type"`
	PermaURL        flexStr `json:"perma_url"`
	Image           flexStr `json:"image"`
	Language        flexStr `json:"language"`
	Year            flexStr `json:"year"`
	PlayCount       flexStr `json:"play_count"`
	ExplicitContent flexStr `json:"explicit_content"`
	MoreInfo        struct {
		Duration          flexStr `json:"duration"`
		Label             flexStr `json:"label"`
		AlbumID           flexStr `json:"album_id"`
		Album             flexStr `json:"album"`
		AlbumURL          flexStr `json:"album_url"`
		HasLyrics         flexStr `json:"has_lyrics"`
		LyricsID          flexStr `json:"lyrics_id"`
		CopyrightText     flexStr `json:"copyright_text"`
		ReleaseDate       flexStr `json:"release_date"`
		EncryptedMediaURL flexStr `json:"encrypted_media_url"`
		ArtistMap         struct {
			PrimaryArtists  []rawArtistMapEntry `json:"primary_artists"`
			FeaturedArtists []rawArtistMapEntry `json:"featured_artists"`
			Artists         []rawArtistMapEntry `json:"artists"`
		} `json:"artistMap"`
	} `json:"more_info"`
}

func (r rawSong) toSong() Song {
	name := DecodeHTML(r.Title.String())
	if name == "" {
		name = DecodeHTML(r.Song.String())
	}
	dl, _ := DecryptMediaURLs(r.MoreInfo.EncryptedMediaURL.String())
	return Song{
		ID:              r.ID.String(),
		Source:          "jiosaavn",
		Name:            name,
		Type:            nonEmpty(r.Type.String(), "song"),
		Year:            r.Year.String(),
		ReleaseDate:     r.MoreInfo.ReleaseDate.String(),
		Duration:        r.MoreInfo.Duration.Int(),
		Label:           DecodeHTML(r.MoreInfo.Label.String()),
		ExplicitContent: r.ExplicitContent.String() == "1" || strings.EqualFold(r.ExplicitContent.String(), "true"),
		PlayCount:       r.PlayCount.Int64(),
		Language:        strings.ToLower(r.Language.String()),
		HasLyrics:       strings.EqualFold(r.MoreInfo.HasLyrics.String(), "true"),
		LyricsID:        r.MoreInfo.LyricsID.String(),
		URL:             r.PermaURL.String(),
		Copyright:       DecodeHTML(r.MoreInfo.CopyrightText.String()),
		Album: AlbumRef{
			ID:   r.MoreInfo.AlbumID.String(),
			Name: DecodeHTML(r.MoreInfo.Album.String()),
			URL:  r.MoreInfo.AlbumURL.String(),
		},
		Artists: SongArtists{
			Primary:  mapRawArtists(r.MoreInfo.ArtistMap.PrimaryArtists),
			Featured: mapRawArtists(r.MoreInfo.ArtistMap.FeaturedArtists),
			All:      mapRawArtists(r.MoreInfo.ArtistMap.Artists),
		},
		Image:       TransformImageURLs(r.Image.String()),
		DownloadURL: dl,
	}
}

func mapRawArtists(list []rawArtistMapEntry) []ArtistRef {
	out := make([]ArtistRef, 0, len(list))
	for _, a := range list {
		img := a.Image.String()
		if img == "" {
			img = a.ImageURL.String()
		}
		out = append(out, ArtistRef{
			ID:    a.ID.String(),
			Name:  DecodeHTML(a.Name.String()),
			Role:  a.Role.String(),
			Type:  nonEmpty(a.Type.String(), "artist"),
			URL:   a.PermaURL.String(),
			Image: TransformImageURLs(img),
		})
	}
	return out
}

type rawAlbum struct {
	ID              flexStr `json:"id"`
	Title           flexStr `json:"title"`
	HeaderDesc      flexStr `json:"header_desc"`
	Subtitle        flexStr `json:"subtitle"`
	Type            flexStr `json:"type"`
	Year            flexStr `json:"year"`
	PlayCount       flexStr `json:"play_count"`
	Language        flexStr `json:"language"`
	ExplicitContent flexStr `json:"explicit_content"`
	PermaURL        flexStr `json:"perma_url"`
	Image           flexStr `json:"image"`
	ListCount       flexStr `json:"list_count"`
	List            json.RawMessage `json:"list"`
	MoreInfo        struct {
		SongCount flexStr `json:"song_count"`
		Music     flexStr `json:"music"`
		Language  flexStr `json:"language"`
		Year      flexStr `json:"year"`
		ArtistMap struct {
			PrimaryArtists  []rawArtistMapEntry `json:"primary_artists"`
			FeaturedArtists []rawArtistMapEntry `json:"featured_artists"`
			Artists         []rawArtistMapEntry `json:"artists"`
		} `json:"artistMap"`
	} `json:"more_info"`
}

func (r rawAlbum) toAlbum() Album {
	songs := decodeRawSongSlice(r.List)
	cnt := r.MoreInfo.SongCount.Int()
	if cnt == 0 {
		cnt = r.ListCount.Int()
	}
	if cnt == 0 {
		cnt = len(songs)
	}
	yr := r.Year.Int()
	if yr == 0 {
		yr = r.MoreInfo.Year.Int()
	}
	desc := DecodeHTML(r.HeaderDesc.String())
	if desc == "" {
		desc = DecodeHTML(r.Subtitle.String())
	}
	if desc == "" {
		desc = DecodeHTML(r.MoreInfo.Music.String())
	}
	lang := strings.ToLower(nonEmpty(r.Language.String(), r.MoreInfo.Language.String()))
	return Album{
		ID:              r.ID.String(),
		Name:            DecodeHTML(r.Title.String()),
		Description:     desc,
		Type:            nonEmpty(r.Type.String(), "album"),
		Year:            yr,
		PlayCount:       r.PlayCount.Int64(),
		Language:        lang,
		ExplicitContent: r.ExplicitContent.String() == "1" || strings.EqualFold(r.ExplicitContent.String(), "true"),
		URL:             r.PermaURL.String(),
		SongCount:       cnt,
		Artists: SongArtists{
			Primary:  mapRawArtists(r.MoreInfo.ArtistMap.PrimaryArtists),
			Featured: mapRawArtists(r.MoreInfo.ArtistMap.FeaturedArtists),
			All:      mapRawArtists(r.MoreInfo.ArtistMap.Artists),
		},
		Image: TransformImageURLs(r.Image.String()),
		Songs: songs,
	}
}

type rawPlaylist struct {
	ID              flexStr `json:"id"`
	Title           flexStr `json:"title"`
	HeaderDesc      flexStr `json:"header_desc"`
	Subtitle        flexStr `json:"subtitle"`
	Type            flexStr `json:"type"`
	Year            flexStr `json:"year"`
	PlayCount       flexStr `json:"play_count"`
	Language        flexStr `json:"language"`
	ExplicitContent flexStr `json:"explicit_content"`
	PermaURL        flexStr `json:"perma_url"`
	Image           flexStr `json:"image"`
	ListCount       flexStr `json:"list_count"`
	List            json.RawMessage `json:"list"`
	MoreInfo        struct {
		SongCount flexStr             `json:"song_count"`
		Language  flexStr             `json:"language"`
		Artists   []rawArtistMapEntry `json:"artists"`
	} `json:"more_info"`
}

func (r rawPlaylist) toPlaylistItem() PlaylistItem {
	songs := decodeRawSongSlice(r.List)
	cnt := r.ListCount.Int()
	if cnt == 0 {
		cnt = r.MoreInfo.SongCount.Int()
	}
	if cnt == 0 {
		cnt = len(songs)
	}
	desc := DecodeHTML(r.HeaderDesc.String())
	if desc == "" {
		desc = DecodeHTML(r.Subtitle.String())
	}
	return PlaylistItem{
		ID:              r.ID.String(),
		Name:            DecodeHTML(r.Title.String()),
		Description:     desc,
		Type:            nonEmpty(r.Type.String(), "playlist"),
		Year:            r.Year.Int(),
		PlayCount:       r.PlayCount.Int64(),
		Language:        strings.ToLower(nonEmpty(r.Language.String(), r.MoreInfo.Language.String())),
		ExplicitContent: r.ExplicitContent.String() == "1" || strings.EqualFold(r.ExplicitContent.String(), "true"),
		URL:             r.PermaURL.String(),
		SongCount:       cnt,
		Artists:         mapRawArtists(r.MoreInfo.Artists),
		Image:           TransformImageURLs(r.Image.String()),
		Songs:           songs,
	}
}

func decodeRawSongSlice(raw json.RawMessage) []Song {
	rawTrim := strings.TrimSpace(string(raw))
	if rawTrim == "" || rawTrim == "null" || rawTrim == `""` || rawTrim[0] != '[' {
		return nil
	}
	var list []rawSong
	if err := json.Unmarshal(raw, &list); err != nil {
		return nil
	}
	out := make([]Song, 0, len(list))
	for _, s := range list {
		if s.ID.String() == "" {
			continue
		}
		out = append(out, s.toSong())
	}
	return out
}

func extractRawSongList(raw json.RawMessage) []Song {
	var wrapper struct {
		Songs []rawSong `json:"songs"`
	}
	if json.Unmarshal(raw, &wrapper) == nil && len(wrapper.Songs) > 0 {
		out := make([]Song, 0, len(wrapper.Songs))
		for _, r := range wrapper.Songs {
			out = append(out, r.toSong())
		}
		return out
	}
	var directMap map[string]json.RawMessage
	if json.Unmarshal(raw, &directMap) == nil {
		var out []Song
		for _, v := range directMap {
			var r rawSong
			if json.Unmarshal(v, &r) == nil && r.ID.String() != "" && (r.Title.String() != "" || r.Song.String() != "") {
				out = append(out, r.toSong())
			}
		}
		return out
	}
	return nil
}

// SearchAll queries JioSaavn autocomplete.get across all entity types.
func (p *JioSaavnProvider) SearchAll(ctx context.Context, query string) (*SearchAllResult, error) {
	query = NormalizeSearchQuery(query)
	if query == "" {
		return &SearchAllResult{}, nil
	}
	type acHit struct {
		ID          flexStr `json:"id"`
		Title       flexStr `json:"title"`
		Image       flexStr `json:"image"`
		PermaURL    flexStr `json:"perma_url"`
		Type        flexStr `json:"type"`
		Description flexStr `json:"description"`
		Position    int     `json:"position"`
		MoreInfo    struct {
			Album          flexStr `json:"album"`
			Music          flexStr `json:"music"`
			Language       flexStr `json:"language"`
			PrimaryArtists flexStr `json:"primary_artists"`
			Singers        flexStr `json:"singers"`
			Year           flexStr `json:"year"`
		} `json:"more_info"`
	}
	type acGroup struct {
		Data     []acHit `json:"data"`
		Position int     `json:"position"`
	}
	var payload struct {
		TopQuery  acGroup `json:"topquery"`
		Songs     acGroup `json:"songs"`
		Albums    acGroup `json:"albums"`
		Artists   acGroup `json:"artists"`
		Playlists acGroup `json:"playlists"`
	}
	if err := p.doCall(ctx, "autocomplete.get", "web6dot0", map[string]string{"query": query}, &payload); err != nil {
		return nil, err
	}
	convert := func(g acGroup) SearchCategory {
		hits := make([]SearchHit, 0, len(g.Data))
		for _, h := range g.Data {
			if h.ID.String() == "" {
				continue
			}
			hits = append(hits, SearchHit{
				ID:             h.ID.String(),
				Title:          DecodeHTML(h.Title.String()),
				Image:          TransformImageURLs(h.Image.String()),
				Album:          DecodeHTML(h.MoreInfo.Album.String()),
				Artist:         DecodeHTML(h.MoreInfo.Music.String()),
				URL:            h.PermaURL.String(),
				Type:           h.Type.String(),
				Language:       strings.ToLower(h.MoreInfo.Language.String()),
				Description:    DecodeHTML(h.Description.String()),
				PrimaryArtists: DecodeHTML(h.MoreInfo.PrimaryArtists.String()),
				Singers:        DecodeHTML(h.MoreInfo.Singers.String()),
				Year:           h.MoreInfo.Year.String(),
			})
		}
		return SearchCategory{Results: hits, Position: g.Position}
	}
	return &SearchAllResult{
		TopQuery:  convert(payload.TopQuery),
		Songs:     convert(payload.Songs),
		Albums:    convert(payload.Albums),
		Artists:   convert(payload.Artists),
		Playlists: convert(payload.Playlists),
	}, nil
}

// SearchSongs searches paginated songs using search.getResults.
func (p *JioSaavnProvider) SearchSongs(ctx context.Context, query string, page, limit int) (*SearchSongsResult, error) {
	query = NormalizeSearchQuery(query)
	if page <= 0 {
		page = 1
	}
	if limit <= 0 || limit > 50 {
		limit = 20
	}
	var payload struct {
		Total   flexStr   `json:"total"`
		Start   flexStr   `json:"start"`
		Results []rawSong `json:"results"`
	}
	if err := p.doCall(ctx, "search.getResults", "web6dot0", map[string]string{
		"q": query,
		"p": strconv.Itoa(page),
		"n": strconv.Itoa(limit),
	}, &payload); err != nil {
		return nil, err
	}
	out := make([]Song, 0, len(payload.Results))
	for _, r := range payload.Results {
		if r.ID.String() != "" {
			out = append(out, r.toSong())
		}
	}
	return &SearchSongsResult{
		Total:   payload.Total.Int(),
		Start:   payload.Start.Int(),
		Results: out,
	}, nil
}

// SearchAlbums searches paginated albums.
func (p *JioSaavnProvider) SearchAlbums(ctx context.Context, query string, page, limit int) (*SearchAlbumsResult, error) {
	query = NormalizeSearchQuery(query)
	if page <= 0 {
		page = 1
	}
	if limit <= 0 || limit > 50 {
		limit = 20
	}
	var payload struct {
		Total   flexStr    `json:"total"`
		Start   flexStr    `json:"start"`
		Results []rawAlbum `json:"results"`
	}
	if err := p.doCall(ctx, "search.getAlbumResults", "web6dot0", map[string]string{
		"q": query,
		"p": strconv.Itoa(page),
		"n": strconv.Itoa(limit),
	}, &payload); err != nil {
		return nil, err
	}
	out := make([]Album, 0, len(payload.Results))
	for _, r := range payload.Results {
		if r.ID.String() != "" {
			out = append(out, r.toAlbum())
		}
	}
	return &SearchAlbumsResult{
		Total:   payload.Total.Int(),
		Start:   payload.Start.Int(),
		Results: out,
	}, nil
}

// SearchArtists searches paginated artists.
func (p *JioSaavnProvider) SearchArtists(ctx context.Context, query string, page, limit int) (*SearchArtistsResult, error) {
	query = NormalizeSearchQuery(query)
	if page <= 0 {
		page = 1
	}
	if limit <= 0 || limit > 50 {
		limit = 20
	}
	var payload struct {
		Total   flexStr `json:"total"`
		Start   flexStr `json:"start"`
		Results []struct {
			ID       flexStr `json:"id"`
			Name     flexStr `json:"name"`
			Title    flexStr `json:"title"`
			Role     flexStr `json:"role"`
			Type     flexStr `json:"type"`
			PermaURL flexStr `json:"perma_url"`
			Image    flexStr `json:"image"`
		} `json:"results"`
	}
	if err := p.doCall(ctx, "search.getArtistResults", "web6dot0", map[string]string{
		"q": query,
		"p": strconv.Itoa(page),
		"n": strconv.Itoa(limit),
	}, &payload); err != nil {
		return nil, err
	}
	out := make([]ArtistRef, 0, len(payload.Results))
	for _, r := range payload.Results {
		id := r.ID.String()
		if id == "" {
			continue
		}
		name := DecodeHTML(nonEmpty(r.Name.String(), r.Title.String()))
		out = append(out, ArtistRef{
			ID:    id,
			Name:  name,
			Role:  r.Role.String(),
			Type:  nonEmpty(r.Type.String(), "artist"),
			URL:   r.PermaURL.String(),
			Image: TransformImageURLs(r.Image.String()),
		})
	}
	return &SearchArtistsResult{
		Total:   payload.Total.Int(),
		Start:   payload.Start.Int(),
		Results: out,
	}, nil
}

// SearchPlaylists searches paginated curated playlists.
func (p *JioSaavnProvider) SearchPlaylists(ctx context.Context, query string, page, limit int) (*SearchPlaylistsResult, error) {
	query = NormalizeSearchQuery(query)
	if page <= 0 {
		page = 1
	}
	if limit <= 0 || limit > 50 {
		limit = 20
	}
	var payload struct {
		Total   flexStr       `json:"total"`
		Start   flexStr       `json:"start"`
		Results []rawPlaylist `json:"results"`
	}
	if err := p.doCall(ctx, "search.getPlaylistResults", "web6dot0", map[string]string{
		"q": query,
		"p": strconv.Itoa(page),
		"n": strconv.Itoa(limit),
	}, &payload); err != nil {
		return nil, err
	}
	out := make([]PlaylistItem, 0, len(payload.Results))
	for _, r := range payload.Results {
		if r.ID.String() != "" {
			out = append(out, r.toPlaylistItem())
		}
	}
	return &SearchPlaylistsResult{
		Total:   payload.Total.Int(),
		Start:   payload.Start.Int(),
		Results: out,
	}, nil
}

// GetSongsByID resolves full playable song payloads from JioSaavn IDs.
func (p *JioSaavnProvider) GetSongsByID(ctx context.Context, ids []string) ([]Song, error) {
	clean := make([]string, 0, len(ids))
	for _, id := range ids {
		id = strings.TrimSpace(id)
		if id != "" {
			clean = append(clean, id)
		}
	}
	if len(clean) == 0 {
		return nil, ErrSongNotFound
	}
	var raw json.RawMessage
	if err := p.doCall(ctx, "song.getDetails", "android", map[string]string{"pids": strings.Join(clean, ",")}, &raw); err != nil {
		return nil, err
	}
	songs := extractRawSongList(raw)
	if len(songs) == 0 {
		return nil, ErrSongNotFound
	}
	return songs, nil
}

// GetSongByLink resolves a song from its JioSaavn share token (`webapi.get?token=...&type=song`).
func (p *JioSaavnProvider) GetSongByLink(ctx context.Context, token string) ([]Song, error) {
	var raw json.RawMessage
	if err := p.doCall(ctx, "webapi.get", "web6dot0", map[string]string{"token": token, "type": "song"}, &raw); err != nil {
		return nil, err
	}
	songs := extractRawSongList(raw)
	if len(songs) == 0 {
		return nil, ErrSongNotFound
	}
	return songs, nil
}

// GetAlbum loads album details and tracklist by JioSaavn album ID.
func (p *JioSaavnProvider) GetAlbum(ctx context.Context, id string) (*Album, error) {
	var ra rawAlbum
	if err := p.doCall(ctx, "content.getAlbumDetails", "web6dot0", map[string]string{"albumid": id}, &ra); err != nil {
		return nil, err
	}
	if ra.ID.String() == "" && ra.Title.String() == "" {
		return nil, errors.New("album not found")
	}
	al := ra.toAlbum()
	return &al, nil
}

// GetAlbumByLink loads an album from its URL share token.
func (p *JioSaavnProvider) GetAlbumByLink(ctx context.Context, token string) (*Album, error) {
	var ra rawAlbum
	if err := p.doCall(ctx, "webapi.get", "web6dot0", map[string]string{"token": token, "type": "album"}, &ra); err != nil {
		return nil, err
	}
	if ra.ID.String() == "" && ra.Title.String() == "" {
		return nil, errors.New("album not found")
	}
	al := ra.toAlbum()
	return &al, nil
}

// GetArtist loads artist metadata, top songs, albums, singles, and similar artists cleanly
// handling upstream polymorphic JSON shapes.
func (p *JioSaavnProvider) GetArtist(ctx context.Context, id string, page, songCount, albumCount int, sortBy, sortOrder string) (*Artist, error) {
	if page < 0 {
		page = 0
	}
	if songCount <= 0 {
		songCount = 20
	}
	if albumCount <= 0 {
		albumCount = 20
	}
	if sortBy == "" {
		sortBy = "popularity"
	}
	if sortOrder == "" {
		sortOrder = "desc"
	}
	return p.fetchArtist(ctx, "artist.getArtistPageDetails", map[string]string{
		"artistId":   id,
		"n_song":     strconv.Itoa(songCount),
		"n_album":    strconv.Itoa(albumCount),
		"page":       strconv.Itoa(page),
		"sort_order": sortOrder,
		"category":   sortBy,
	})
}

// GetArtistByLink loads an artist from a JioSaavn link token.
func (p *JioSaavnProvider) GetArtistByLink(ctx context.Context, token string) (*Artist, error) {
	return p.fetchArtist(ctx, "webapi.get", map[string]string{
		"token": token,
		"type":  "artist",
	})
}

func (p *JioSaavnProvider) fetchArtist(ctx context.Context, endpoint string, params map[string]string) (*Artist, error) {
	var raw struct {
		ArtistID           flexStr `json:"artistId"`
		ID                 flexStr `json:"id"`
		Name               flexStr `json:"name"`
		URL                flexStr `json:"url"`
		PermaURL           flexStr `json:"perma_url"`
		Type               flexStr `json:"type"`
		FollowerCount      flexStr `json:"follower_count"`
		FanCount           flexStr `json:"fan_count"`
		IsVerified         bool    `json:"isVerified"`
		DominantLanguage   flexStr `json:"dominantLanguage"`
		DominantType       flexStr `json:"dominantType"`
		Bio                json.RawMessage `json:"bio"`
		DOB                flexStr         `json:"dob"`
		AvailableLanguages []string        `json:"availableLanguages"`
		IsRadioPresent     bool            `json:"isRadioPresent"`
		Image              flexStr         `json:"image"`
		URLs               struct {
			Overview flexStr `json:"overview"`
		} `json:"urls"`
		TopSongs       json.RawMessage `json:"topSongs"`
		TopAlbums      json.RawMessage `json:"topAlbums"`
		Singles        json.RawMessage `json:"singles"`
		SimilarArtists json.RawMessage `json:"similarArtists"`
	}
	if err := p.doCall(ctx, endpoint, "web6dot0", params, &raw); err != nil {
		return nil, err
	}
	aid := nonEmpty(raw.ArtistID.String(), raw.ID.String())
	if aid == "" && raw.Name.String() == "" {
		return nil, errors.New("artist not found")
	}
	artistURL := nonEmpty(raw.URLs.Overview.String(), nonEmpty(raw.PermaURL.String(), raw.URL.String()))
	out := &Artist{
		ID:                 aid,
		Name:               DecodeHTML(raw.Name.String()),
		URL:                artistURL,
		Type:               nonEmpty(raw.Type.String(), "artist"),
		FollowerCount:      raw.FollowerCount.Int64(),
		FanCount:           raw.FanCount.String(),
		IsVerified:         raw.IsVerified,
		DominantLanguage:   raw.DominantLanguage.String(),
		DominantType:       raw.DominantType.String(),
		Bio:                parseArtistBio(raw.Bio),
		DOB:                raw.DOB.String(),
		AvailableLanguages: raw.AvailableLanguages,
		IsRadioPresent:     raw.IsRadioPresent,
		Image:              TransformImageURLs(raw.Image.String()),
		TopSongs:           parsePolymorphicSongs(raw.TopSongs),
		TopAlbums:          parsePolymorphicAlbums(raw.TopAlbums),
		Singles:            parsePolymorphicSongs(raw.Singles),
		SimilarArtists:     parseSimilarArtists(raw.SimilarArtists),
	}
	return out, nil
}

func parseArtistBio(raw json.RawMessage) []ArtistBioSection {
	s := strings.TrimSpace(string(raw))
	if s == "" || s == "null" {
		return nil
	}
	if s[0] == '"' {
		var nested string
		if json.Unmarshal(raw, &nested) == nil && strings.TrimSpace(nested) != "" {
			raw = []byte(nested)
		}
	}
	var bio []ArtistBioSection
	_ = json.Unmarshal(raw, &bio)
	return bio
}

func parsePolymorphicSongs(raw json.RawMessage) []Song {
	s := strings.TrimSpace(string(raw))
	if s == "" || s == "null" {
		return nil
	}
	if s[0] == '[' {
		return decodeRawSongSlice(raw)
	}
	var wrapped struct {
		Songs []rawSong `json:"songs"`
	}
	if json.Unmarshal(raw, &wrapped) == nil {
		out := make([]Song, 0, len(wrapped.Songs))
		for _, r := range wrapped.Songs {
			out = append(out, r.toSong())
		}
		return out
	}
	return nil
}

func parsePolymorphicAlbums(raw json.RawMessage) []Album {
	s := strings.TrimSpace(string(raw))
	if s == "" || s == "null" {
		return nil
	}
	var direct []rawAlbum
	if s[0] == '[' && json.Unmarshal(raw, &direct) == nil {
		out := make([]Album, 0, len(direct))
		for _, r := range direct {
			out = append(out, r.toAlbum())
		}
		return out
	}
	var wrapped struct {
		Albums []rawAlbum `json:"albums"`
	}
	if json.Unmarshal(raw, &wrapped) == nil {
		out := make([]Album, 0, len(wrapped.Albums))
		for _, r := range wrapped.Albums {
			out = append(out, r.toAlbum())
		}
		return out
	}
	return nil
}

func parseSimilarArtists(raw json.RawMessage) []ArtistRef {
	s := strings.TrimSpace(string(raw))
	if s == "" || s == "null" || s[0] != '[' {
		return nil
	}
	var entries []rawArtistMapEntry
	if json.Unmarshal(raw, &entries) != nil {
		return nil
	}
	return mapRawArtists(entries)
}

// GetPlaylist loads editorial or shared playlist metadata and tracks.
func (p *JioSaavnProvider) GetPlaylist(ctx context.Context, id string, page, limit int) (*PlaylistItem, error) {
	if page <= 0 {
		page = 1
	}
	if limit <= 0 || limit > 100 {
		limit = 50
	}
	var rp rawPlaylist
	if err := p.doCall(ctx, "playlist.getDetails", "web6dot0", map[string]string{
		"listid": id,
		"n":      strconv.Itoa(limit),
		"p":      strconv.Itoa(page),
	}, &rp); err != nil {
		return nil, err
	}
	if rp.ID.String() == "" && rp.Title.String() == "" {
		return nil, ErrPlaylistNotFound
	}
	pl := rp.toPlaylistItem()
	if len(pl.Songs) > limit {
		pl.Songs = pl.Songs[:limit]
	}
	return &pl, nil
}

// GetPlaylistByLink loads a playlist from its JioSaavn link token.
func (p *JioSaavnProvider) GetPlaylistByLink(ctx context.Context, token string, page, limit int) (*PlaylistItem, error) {
	if page <= 0 {
		page = 1
	}
	if limit <= 0 || limit > 100 {
		limit = 50
	}
	var rp rawPlaylist
	if err := p.doCall(ctx, "webapi.get", "web6dot0", map[string]string{
		"token": token,
		"type":  "playlist",
		"n":     strconv.Itoa(limit),
		"p":     strconv.Itoa(page),
	}, &rp); err != nil {
		return nil, err
	}
	if rp.ID.String() == "" && rp.Title.String() == "" {
		return nil, ErrPlaylistNotFound
	}
	pl := rp.toPlaylistItem()
	if len(pl.Songs) > limit {
		pl.Songs = pl.Songs[:limit]
	}
	return &pl, nil
}

// GetSongSuggestions creates a JioSaavn web radio station seeded by songID and falls back to artist search.
func (p *JioSaavnProvider) GetSongSuggestions(ctx context.Context, songID string, limit int) ([]Song, error) {
	if limit <= 0 || limit > 50 {
		limit = 15
	}
	entityID, _ := json.Marshal([]string{url.QueryEscape(songID)})
	var st struct {
		StationID string `json:"stationid"`
	}
	err := p.doCall(ctx, "webradio.createEntityStation", "android", map[string]string{
		"entity_id":   string(entityID),
		"entity_type": "queue",
	}, &st)
	if err == nil && st.StationID != "" {
		var raw map[string]json.RawMessage
		if gErr := p.doCall(ctx, "webradio.getSong", "android", map[string]string{
			"stationid": st.StationID,
			"k":         strconv.Itoa(limit),
		}, &raw); gErr == nil {
			var out []Song
			for k, v := range raw {
				if k == "stationid" {
					continue
				}
				var entry struct {
					Song rawSong `json:"song"`
				}
				if json.Unmarshal(v, &entry) == nil && entry.Song.ID.String() != "" {
					out = append(out, entry.Song.toSong())
					if len(out) >= limit {
						return out, nil
					}
				}
			}
			if len(out) > 0 {
				return out, nil
			}
		}
	}

	// Deterministic cold-start/WAF fallback matching artist or song name via SearchSongs.
	songs, sErr := p.GetSongsByID(ctx, []string{songID})
	if sErr != nil || len(songs) == 0 {
		return nil, sErr
	}
	query := primaryArtistName(songs[0])
	if query == "" {
		query = songs[0].Name
	}
	if query == "" {
		return nil, nil
	}
	sr, searchErr := p.SearchSongs(ctx, query, 1, limit+2)
	if searchErr != nil {
		return nil, searchErr
	}
	out := make([]Song, 0, limit)
	for _, s := range sr.Results {
		if s.ID == songID {
			continue
		}
		out = append(out, s)
		if len(out) >= limit {
			break
		}
	}
	return out, nil
}

// GetBrowseModules fetches editorial homepage charts, playlists, new albums, and trending songs,
// cached briefly in RAM to prevent hammering upstream endpoints.
func (p *JioSaavnProvider) GetBrowseModules(ctx context.Context) (*BrowseModules, error) {
	p.browseMu.RLock()
	if p.browseData != nil && time.Since(p.browseAt) < browseCacheTTL {
		cached := p.browseData
		p.browseMu.RUnlock()
		return cached, nil
	}
	p.browseMu.RUnlock()

	var raw struct {
		Charts       []rawPlaylist `json:"charts"`
		TopPlaylists []rawPlaylist `json:"top_playlists"`
		NewAlbums    []rawAlbum    `json:"new_albums"`
		NewTrending  []json.RawMessage `json:"new_trending"`
	}
	_ = p.doCall(ctx, "content.getBrowseModules", "web6dot0", map[string]string{}, &raw)

	bm := &BrowseModules{}
	for _, c := range raw.Charts {
		if c.ID.String() != "" {
			bm.Charts = append(bm.Charts, c.toPlaylistItem())
		}
	}
	for _, pl := range raw.TopPlaylists {
		if pl.ID.String() != "" {
			bm.Playlists = append(bm.Playlists, pl.toPlaylistItem())
		}
	}
	for _, al := range raw.NewAlbums {
		if al.ID.String() != "" {
			bm.Albums = append(bm.Albums, al.toAlbum())
		}
	}
	for _, itemRaw := range raw.NewTrending {
		var rs rawSong
		if json.Unmarshal(itemRaw, &rs) == nil && rs.ID.String() != "" && rs.MoreInfo.EncryptedMediaURL.String() != "" {
			bm.Trending = append(bm.Trending, rs.toSong())
			continue
		}
		var ra rawAlbum
		if json.Unmarshal(itemRaw, &ra) == nil && ra.ID.String() != "" && ra.Type.String() == "album" {
			bm.Albums = append(bm.Albums, ra.toAlbum())
		}
	}

	// If new_trending from browse modules lacks playable song links, enrich via content.getTrending.
	if len(bm.Trending) < 6 {
		var tr []rawSong
		if p.doCall(ctx, "content.getTrending", "web6dot0", map[string]string{
			"entity_type":     "song",
			"entity_language": "hindi",
		}, &tr) == nil {
			seen := make(map[string]struct{}, len(bm.Trending))
			for _, s := range bm.Trending {
				seen[s.ID] = struct{}{}
			}
			for _, rs := range tr {
				s := rs.toSong()
				if s.ID == "" {
					continue
				}
				if _, dup := seen[s.ID]; !dup {
					seen[s.ID] = struct{}{}
					bm.Trending = append(bm.Trending, s)
				}
			}
		}
	}

	if len(bm.Trending) > 0 || len(bm.Charts) > 0 || len(bm.Playlists) > 0 {
		p.browseMu.Lock()
		p.browseData = bm
		p.browseAt = time.Now()
		p.browseMu.Unlock()
	}
	return bm, nil
}

// GetUpstreamLyrics retrieves native JioSaavn lyrics text (tier-5 static fallback).
func (p *JioSaavnProvider) GetUpstreamLyrics(ctx context.Context, songID, lyricsID string) (string, string, string, error) {
	if lyricsID == "" {
		lyricsID = songID
	}
	var payload struct {
		Lyrics     string `json:"lyrics"`
		LyricsText string `json:"lyrics_text"`
		Snippet    string `json:"snippet"`
		Copyright  string `json:"copyright"`
	}
	if err := p.doCall(ctx, "lyrics.getLyrics", "web6dot0", map[string]string{
		"lyrics_id": lyricsID,
		"pid":       songID,
	}, &payload); err != nil {
		return "", "", "", err
	}
	raw := nonEmpty(payload.Lyrics, payload.LyricsText)
	if strings.TrimSpace(raw) == "" {
		return "", "", "", errors.New("lyrics not found")
	}
	cleaned := strings.ReplaceAll(strings.ReplaceAll(raw, "<br>", "\n"), "<br/>", "\n")
	cleaned = strings.ReplaceAll(cleaned, "<br />", "\n")
	return DecodeHTML(cleaned), DecodeHTML(payload.Snippet), DecodeHTML(payload.Copyright), nil
}

func nonEmpty(a, b string) string {
	if strings.TrimSpace(a) != "" {
		return a
	}
	return b
}
