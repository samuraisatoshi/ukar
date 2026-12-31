package main

import "context"

func (r *mansRuntime) rememberEpisodeFor(ctx context.Context, ws, scopeKey, topic string, id int64) {
	if id < 1 {
		return
	}
	r.mu.Lock()
	r.lastEpisode[scopeKey] = id
	if scopeKey != "ws:"+ws {
		r.lastEpisode[ws] = id
	}
	r.mu.Unlock()
	if r.state != nil {
		if err := r.state.SaveEpisode(ctx, ws, scopeKey, topic, id); err != nil {
			r.warn("state.save_episode", ws, err)
		}
	}
}

func (r *mansRuntime) currentEpisodeFor(ctx context.Context, ws, scopeKey string) int64 {
	if r.state != nil {
		if id, err := r.state.LatestEpisode(ctx, ws, scopeKey); err == nil && id > 0 {
			return id
		}
	}
	r.mu.Lock()
	defer r.mu.Unlock()
	if id := r.lastEpisode[scopeKey]; id > 0 {
		return id
	}
	return r.lastEpisode[ws]
}

func (r *mansRuntime) rememberAntigenFor(ctx context.Context, ws, cardID, topic, antigenID string) {
	if antigenID == "" {
		return
	}
	r.rememberAntigen(ws, cardID, antigenID)
	if r.state != nil {
		if err := r.state.RecordAntigen(ctx, ws, cardID, topic, antigenID); err != nil {
			r.warn("state.record_antigen", ws, err)
		}
	}
}

func (r *mansRuntime) popAntigensFor(ctx context.Context, ws, cardID string) []string {
	seen := make(map[string]struct{})
	var out []string
	add := func(id string) {
		if id == "" {
			return
		}
		if _, dup := seen[id]; dup {
			return
		}
		seen[id] = struct{}{}
		out = append(out, id)
	}
	for _, id := range r.popAntigens(ws, cardID) {
		add(id)
	}
	if r.state != nil {
		if ids, err := r.state.ListOpenAntigens(ctx, ws, cardID); err == nil {
			for _, id := range ids {
				add(id)
				_ = r.state.MarkAntigenResolved(ctx, ws, cardID, id)
			}
		} else {
			r.warn("state.list_open_antigens", ws, err)
		}
		for _, id := range out {
			_ = r.state.MarkAntigenResolved(ctx, ws, cardID, id)
		}
	}
	return out
}
