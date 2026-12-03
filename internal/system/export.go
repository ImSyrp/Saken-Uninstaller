package system

import (
	"bytes"
	"encoding/json"
	"fmt"
	"html"
	"sort"
	"strconv"
	"strings"
	"time"
)

type exportColumnDef struct {
	ID      string
	Header  string
	JSONKey string
}

var allExportColumns = []exportColumnDef{
	{ID: "application", Header: "Application", JSONKey: "application"},
	{ID: "size", Header: "Size", JSONKey: "size"},
	{ID: "version", Header: "Version", JSONKey: "version"},
	{ID: "type", Header: "Type", JSONKey: "type"},
	{ID: "installDate", Header: "Install Date", JSONKey: "installDate"},
	{ID: "company", Header: "Company", JSONKey: "company"},
	{ID: "installLocation", Header: "Install Location", JSONKey: "installLocation"},
	{ID: "uninstallCommand", Header: "Uninstall Command", JSONKey: "uninstallCommand"},
	{ID: "website", Header: "Website", JSONKey: "website"},
}

var exportColumnIndex = func() map[string]exportColumnDef {
	m := make(map[string]exportColumnDef, len(allExportColumns))
	for _, col := range allExportColumns {
		m[col.ID] = col
	}
	return m
}()

func normalizeExportColumns(cols []string) []exportColumnDef {
	seen := make(map[string]struct{}, len(cols))
	out := make([]exportColumnDef, 0, len(allExportColumns))
	for _, raw := range cols {
		id := strings.TrimSpace(raw)
		if def, ok := exportColumnIndex[id]; ok {
			if _, dup := seen[id]; !dup {
				seen[id] = struct{}{}
				out = append(out, def)
			}
		}
	}
	if len(out) == 0 {
		out = append(out, allExportColumns...)
	}
	return out
}

func sortAppsForExport(apps []InstalledApp) []InstalledApp {
	sorted := make([]InstalledApp, len(apps))
	copy(sorted, apps)
	sort.SliceStable(sorted, func(i, j int) bool {
		return strings.ToLower(sorted[i].Name) < strings.ToLower(sorted[j].Name)
	})
	return sorted
}

func formatExportBytes(size int64) string {
	if size <= 0 {
		return ""
	}
	const unit = 1024.0
	f := float64(size)
	switch {
	case f >= unit*unit*unit:
		return fmt.Sprintf("%.2f GB", f/(unit*unit*unit))
	case f >= unit*unit:
		return fmt.Sprintf("%.1f MB", f/(unit*unit))
	case f >= unit:
		return fmt.Sprintf("%.1f KB", f/unit)
	default:
		return fmt.Sprintf("%d B", size)
	}
}

func formatExportDate(raw string) string {
	trimmed := strings.TrimSpace(raw)
	if len(trimmed) == 8 {
		allDigits := true
		for i := 0; i < 8; i++ {
			if trimmed[i] < '0' || trimmed[i] > '9' {
				allDigits = false
				break
			}
		}
		if allDigits {
			return trimmed[:4] + "-" + trimmed[4:6] + "-" + trimmed[6:8]
		}
	}
	return trimmed
}

func deriveAppTypeLabel(app InstalledApp) string {
	if strings.EqualFold(strings.TrimSpace(app.Source), "portable") {
		return "Portable"
	}
	cmdLower := strings.ToLower(app.UninstallString + " " + app.QuietUninstallString)
	if strings.Contains(cmdLower, "msiexec") {
		return "MSI"
	}
	switch strings.ToLower(strings.TrimSpace(app.Arch)) {
	case "64-bit", "x64":
		return "64-bit"
	case "32-bit", "x86":
		return "32-bit"
	case "user":
		return "User"
	default:
		if strings.TrimSpace(app.Arch) != "" {
			return strings.TrimSpace(app.Arch)
		}
		return "Standard"
	}
}

func resolveAppWebsite(app InstalledApp) string {
	if w := strings.TrimSpace(app.Website); w != "" {
		return w
	}
	return strings.TrimSpace(app.HelpLink)
}

func resolveAppUninstallCmd(app InstalledApp) string {
	if c := strings.TrimSpace(app.UninstallString); c != "" {
		return c
	}
	return strings.TrimSpace(app.QuietUninstallString)
}

func appColumnValue(app InstalledApp, colID string) string {
	switch colID {
	case "application":
		return strings.TrimSpace(app.Name)
	case "size":
		return formatExportBytes(app.SizeBytes)
	case "version":
		return strings.TrimSpace(app.Version)
	case "type":
		return deriveAppTypeLabel(app)
	case "installDate":
		return formatExportDate(app.InstallDate)
	case "company":
		return strings.TrimSpace(app.Publisher)
	case "installLocation":
		if strings.TrimSpace(app.InstallLocation) != "" {
			return strings.TrimSpace(app.InstallLocation)
		}
		return strings.TrimSpace(app.OpenLocation)
	case "uninstallCommand":
		return resolveAppUninstallCmd(app)
	case "website":
		return resolveAppWebsite(app)
	default:
		return ""
	}
}

// GenerateAppsJSON produces formatted JSON containing only the chosen columns in deterministic order.
func GenerateAppsJSON(apps []InstalledApp, columns []string, now time.Time) ([]byte, error) {
	cols := normalizeExportColumns(columns)
	sorted := sortAppsForExport(apps)

	var buf bytes.Buffer
	buf.WriteString("{\n")
	exportedAt, _ := json.Marshal(now.Format(time.RFC3339))
	buf.WriteString(`  "exportedAt": `)
	buf.Write(exportedAt)
	buf.WriteString(",\n")
	buf.WriteString(fmt.Sprintf(`  "totalApps": %d,`, len(sorted)))
	buf.WriteString("\n")
	buf.WriteString(`  "applications": [`)
	if len(sorted) == 0 {
		buf.WriteString("]\n}\n")
		return buf.Bytes(), nil
	}
	buf.WriteString("\n")

	for idx, app := range sorted {
		buf.WriteString("    {\n")
		for colIdx, col := range cols {
			keyJSON, err := json.Marshal(col.JSONKey)
			if err != nil {
				return nil, err
			}
			valJSON, err := json.Marshal(appColumnValue(app, col.ID))
			if err != nil {
				return nil, err
			}
			buf.WriteString("      ")
			buf.Write(keyJSON)
			buf.WriteString(": ")
			buf.Write(valJSON)
			if colIdx < len(cols)-1 {
				buf.WriteString(",")
			}
			buf.WriteString("\n")
		}
		if idx < len(sorted)-1 {
			buf.WriteString("    },\n")
		} else {
			buf.WriteString("    }\n")
		}
	}
	buf.WriteString("  ]\n}\n")
	return buf.Bytes(), nil
}

func isSafeHTTPURL(raw string) bool {
	lower := strings.ToLower(strings.TrimSpace(raw))
	return strings.HasPrefix(lower, "https://") || strings.HasPrefix(lower, "http://")
}

// GenerateAppsHTML produces a standalone dark-themed HTML5 inventory report with instant search and sorting.
func GenerateAppsHTML(apps []InstalledApp, columns []string, now time.Time) string {
	cols := normalizeExportColumns(columns)
	sorted := sortAppsForExport(apps)
	dateLabel := now.Format("2006-01-02 15:04")

	var b strings.Builder
	b.WriteString(`<!DOCTYPE html>
<html lang="en">
<head>
<meta charset="utf-8" />
<meta name="viewport" content="width=device-width, initial-scale=1.0" />
<title>Saken Uninstaller — Installed Applications Export</title>
<style>
  :root {
    --bg: #09090b;
    --surface: #111114;
    --surface-hover: #18181d;
    --border: #27272a;
    --text: #f4f4f5;
    --muted: #a1a1aa;
    --dim: #71717a;
    --accent: #10b981;
  }
  * { box-sizing: border-box; }
  body {
    margin: 0;
    padding: 28px;
    background: var(--bg);
    color: var(--text);
    font-family: -apple-system, BlinkMacSystemFont, "Segoe UI", Roboto, sans-serif;
    font-size: 13px;
    line-height: 1.45;
  }
  .container { max-width: 1440px; margin: 0 auto; }
  .header {
    display: flex;
    flex-wrap: wrap;
    align-items: center;
    justify-content: space-between;
    gap: 16px;
    padding: 18px 20px;
    background: var(--surface);
    border: 1px solid var(--border);
    border-radius: 10px;
    margin-bottom: 16px;
  }
  .brand { display: flex; align-items: center; gap: 10px; }
  .dot { width: 10px; height: 10px; border-radius: 999px; background: var(--accent); box-shadow: 0 0 12px rgba(16,185,129,0.55); }
  h1 { margin: 0; font-size: 16px; font-weight: 600; letter-spacing: -0.01em; }
  .meta { color: var(--muted); font-size: 12px; margin-top: 2px; font-family: ui-monospace, SFMono-Regular, Consolas, monospace; }
  .controls { display: flex; align-items: center; gap: 12px; flex-wrap: wrap; }
  .search {
    width: 280px;
    max-width: 100%;
    height: 34px;
    padding: 0 12px;
    background: var(--bg);
    color: var(--text);
    border: 1px solid var(--border);
    border-radius: 6px;
    font-size: 12.5px;
    outline: none;
  }
  .search:focus { border-color: var(--accent); }
  .count-pill {
    padding: 5px 10px;
    border-radius: 999px;
    background: rgba(16, 185, 129, 0.12);
    border: 1px solid rgba(16, 185, 129, 0.35);
    color: #34d399;
    font-family: ui-monospace, SFMono-Regular, Consolas, monospace;
    font-size: 11.5px;
  }
  .table-wrap {
    background: var(--surface);
    border: 1px solid var(--border);
    border-radius: 10px;
    overflow: auto;
  }
  table { width: 100%; border-collapse: collapse; text-align: left; }
  thead th {
    position: sticky;
    top: 0;
    background: #0d0d10;
    color: var(--muted);
    font-family: ui-monospace, SFMono-Regular, Consolas, monospace;
    font-size: 11px;
    text-transform: uppercase;
    letter-spacing: 0.05em;
    padding: 11px 14px;
    border-bottom: 1px solid var(--border);
    white-space: nowrap;
    cursor: pointer;
    user-select: none;
  }
  thead th:hover { color: var(--text); }
  tbody tr { border-bottom: 1px solid var(--border); }
  tbody tr:last-child { border-bottom: none; }
  tbody tr:hover { background: var(--surface-hover); }
  td { padding: 10px 14px; vertical-align: top; color: #e4e4e7; }
  td.app-name { font-weight: 600; color: var(--text); min-width: 180px; }
  td.mono { font-family: ui-monospace, SFMono-Regular, Consolas, monospace; font-size: 12px; color: var(--muted); word-break: break-all; }
  td.num { text-align: right; white-space: nowrap; font-variant-numeric: tabular-nums; }
  .badge {
    display: inline-block;
    padding: 2px 7px;
    border-radius: 4px;
    border: 1px solid var(--border);
    background: var(--bg);
    color: #d4d4d8;
    font-family: ui-monospace, SFMono-Regular, Consolas, monospace;
    font-size: 11px;
    white-space: nowrap;
  }
  a { color: #34d399; text-decoration: none; }
  a:hover { text-decoration: underline; }
  .empty { color: var(--dim); }
</style>
</head>
<body>
<div class="container">
  <header class="header">
    <div>
      <div class="brand">
        <span class="dot"></span>
        <h1>Saken Uninstaller — Installed Applications Inventory</h1>
      </div>
      <div class="meta">Generated: ` + html.EscapeString(dateLabel) + ` · Total applications: ` + strconv.Itoa(len(sorted)) + `</div>
    </div>
    <div class="controls">
      <input id="searchInput" class="search" type="search" placeholder="Search applications, publishers, paths..." />
      <span id="visibleCount" class="count-pill">` + strconv.Itoa(len(sorted)) + ` / ` + strconv.Itoa(len(sorted)) + `</span>
    </div>
  </header>
  <div class="table-wrap">
    <table id="appsTable">
      <thead>
        <tr>`)

	for i, col := range cols {
		alignClass := ""
		if col.ID == "size" {
			alignClass = ` class="num"`
		}
		b.WriteString(`<th` + alignClass + ` data-col="` + strconv.Itoa(i) + `">` + html.EscapeString(col.Header) + `</th>`)
	}

	b.WriteString(`</tr>
      </thead>
      <tbody>`)

	for _, app := range sorted {
		b.WriteString("\n        <tr>")
		for _, col := range cols {
			val := appColumnValue(app, col.ID)
			switch col.ID {
			case "application":
				b.WriteString(`<td class="app-name">` + html.EscapeString(val) + `</td>`)
			case "size":
				disp := val
				if disp == "" {
					disp = "—"
				}
				b.WriteString(`<td class="mono num" data-sort="` + strconv.FormatInt(app.SizeBytes, 10) + `">` + html.EscapeString(disp) + `</td>`)
			case "type":
				b.WriteString(`<td><span class="badge">` + html.EscapeString(val) + `</span></td>`)
			case "installLocation", "uninstallCommand":
				if val == "" {
					b.WriteString(`<td class="mono empty">—</td>`)
				} else {
					b.WriteString(`<td class="mono">` + html.EscapeString(val) + `</td>`)
				}
			case "website":
				if isSafeHTTPURL(val) {
					esc := html.EscapeString(val)
					b.WriteString(`<td class="mono"><a href="` + esc + `" target="_blank" rel="noopener noreferrer">` + esc + `</a></td>`)
				} else if val == "" {
					b.WriteString(`<td class="mono empty">—</td>`)
				} else {
					b.WriteString(`<td class="mono">` + html.EscapeString(val) + `</td>`)
				}
			default:
				if val == "" {
					b.WriteString(`<td class="empty">—</td>`)
				} else {
					b.WriteString(`<td>` + html.EscapeString(val) + `</td>`)
				}
			}
		}
		b.WriteString(`</tr>`)
	}

	b.WriteString(`
      </tbody>
    </table>
  </div>
</div>
<script>
(function() {
  var input = document.getElementById('searchInput');
  var table = document.getElementById('appsTable');
  var tbody = table.querySelector('tbody');
  var rows = Array.prototype.slice.call(tbody.querySelectorAll('tr'));
  var countEl = document.getElementById('visibleCount');
  var total = rows.length;
  var sortState = { idx: 0, asc: true };

  input.addEventListener('input', function() {
    var q = input.value.trim().toLowerCase();
    var visible = 0;
    for (var i = 0; i < rows.length; i++) {
      var text = rows[i].textContent.toLowerCase();
      var match = !q || text.indexOf(q) !== -1;
      rows[i].style.display = match ? '' : 'none';
      if (match) visible++;
    }
    countEl.textContent = visible + ' / ' + total;
  });

  var headers = table.querySelectorAll('thead th');
  for (var h = 0; h < headers.length; h++) {
    headers[h].addEventListener('click', (function(colIdx) {
      return function() {
        var asc = sortState.idx === colIdx ? !sortState.asc : true;
        sortState = { idx: colIdx, asc: asc };
        rows.sort(function(a, b) {
          var cellA = a.children[colIdx];
          var cellB = b.children[colIdx];
          var numA = cellA.getAttribute('data-sort');
          var numB = cellB.getAttribute('data-sort');
          if (numA !== null && numB !== null) {
            return asc ? (Number(numA) - Number(numB)) : (Number(numB) - Number(numA));
          }
          var txtA = (cellA.textContent || '').trim().toLowerCase();
          var txtB = (cellB.textContent || '').trim().toLowerCase();
          return asc ? txtA.localeCompare(txtB) : txtB.localeCompare(txtA);
        });
        for (var r = 0; r < rows.length; r++) tbody.appendChild(rows[r]);
      };
    })(h));
  }
})();
</script>
</body>
</html>
`)
	return b.String()
}

// ExportAppsToFile writes either HTML or JSON output for the requested applications and columns.
func ExportAppsToFile(outputPath string, req AppExportRequest) (AppExportResult, error) {
	format := strings.ToLower(strings.TrimSpace(req.Format))
	if format != "json" {
		format = "html"
	}

	now := time.Now()
	var data []byte
	if format == "json" {
		encoded, err := GenerateAppsJSON(req.Apps, req.Columns, now)
		if err != nil {
			return AppExportResult{}, fmt.Errorf("encode applications JSON: %w", err)
		}
		data = encoded
	} else {
		data = []byte(GenerateAppsHTML(req.Apps, req.Columns, now))
	}

	if err := WriteFileAtomic(outputPath, data, 0o644); err != nil {
		return AppExportResult{}, fmt.Errorf("write export file: %w", err)
	}

	return AppExportResult{
		FilePath: outputPath,
		Format:   format,
		AppCount: len(req.Apps),
	}, nil
}
