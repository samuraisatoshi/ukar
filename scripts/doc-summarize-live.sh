#!/usr/bin/env sh
# Live value check of doc_summarize (card CD-DOC-SUMMARIZE-TOOL-D1, criterion 7).
#
# What it does: it builds the real doc_summarize graph in-process, over the real Ollama model
# (gemma4:12b-mlx) and the real files of this repository. It needs no core and no database.
# It runs the overview type on 8 documents and the fit type on 12 need and document pairs.
# Targets: the average overview costs at most 15% of the source tokens, and fit is right on at least 11 of 12 pairs.
#
# Needs: Ollama running (OLLAMA_URL, default http://localhost:11434) with gemma4:12b-mlx installed.
# The model is loaded with a warm-up call before the run and freed at the end.
#
# Usage:
#   scripts/doc-summarize-live.sh                      # print the table
#   DOCSUMMARY_LIVE_OUT=/path/report.json scripts/doc-summarize-live.sh   # keep the JSON report
#   DOCSUMMARY_LIVE_TIMEOUT=default scripts/doc-summarize-live.sh   # use the production timeout (90 s)
#
# Without DOCSUMMARY_LIVE_TIMEOUT the run uses a timeout of 5 minutes per call. A run takes about 11 minutes.
# The exit code is 0 when every request answers 200 and the checks pass. One failed request makes it 1.
# Then read the last lines: they still print the average overview cost and the fit count.
set -eu
cd "$(dirname "$0")/.."
unset UKAR_WORKSPACE_ID UKAR_PG_DSN
exec env GOFLAGS=-mod=mod go test -count=1 -tags live -run TestDocSummaryLive -v -timeout 30m ./cmd/ukar-core/
