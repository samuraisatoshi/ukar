package webui

import "embed"

//go:embed assets/htmx.min.js assets/style.css assets/workspace-ui.js assets/pty-viewer.js assets/xterm.js assets/xterm.css assets/pty.css assets/addon-fit.js assets/favicon.svg
var AssetFS embed.FS

//go:embed templates/base.html templates/dashboard.html templates/workspaces.html templates/workspace_detail.html templates/kanban.html templates/ado_sync.html templates/credentials.html templates/pty.html
var templateFS embed.FS


