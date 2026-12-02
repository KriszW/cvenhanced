package web

import "html/template"

type pageData struct {
	BasePath     string
	Title        string
	Subtitle     string
	Error        string
	Notice       string
	CSRFToken    string
	AppURL       string
	Authorize    authFormFields
	Account      *accountView
	RedirectBack string
}

type authFormFields struct {
	HasAuth             bool
	ClientID            string
	RedirectURI         string
	ResponseType        string
	Scope               string
	State               string
	Nonce               string
	CodeChallenge       string
	CodeChallengeMethod string
	Prompt              string
}

type userRow struct {
	ID          string
	Username    string
	DisplayName string
	Email       string
	Groups      string
	IsAdmin     bool
	Disabled    bool
	IsSelf      bool
}

type accountView struct {
	Username    string
	DisplayName string
	Email       string
	Groups      string
	Roles       string
	IsAdmin     bool
	Users       []userRow
}

var pageTemplates = template.Must(template.New("idp").Parse(`
{{define "head"}}<!doctype html>
<html lang="en">
<head>
  <meta charset="utf-8">
  <meta name="viewport" content="width=device-width, initial-scale=1">
  <title>{{.Title}} — CVEnhanced Sign-In</title>
  <style>
    :root {
      color-scheme: dark;
      --bg: #101216;
      --surface: #181b21;
      --surface-2: #20242c;
      --border: #2e3440;
      --text: #eef1f6;
      --muted: #a1a9b8;
      --accent: #60a5fa;
      --btn-bg: #1d4ed8;
      --btn-hover: #1e40af;
      --danger: #ef4444;
      --danger-bg: rgba(239, 68, 68, 0.14);
      --ok: #22c55e;
      --ok-bg: rgba(34, 197, 94, 0.14);
    }
    * { box-sizing: border-box; }
    body {
      margin: 0;
      min-height: 100vh;
      font-family: system-ui, -apple-system, Segoe UI, Roboto, sans-serif;
      background: radial-gradient(circle at top, #171c26 0%, var(--bg) 60%);
      color: var(--text);
      display: flex;
      align-items: center;
      justify-content: center;
      padding: 24px 16px;
      line-height: 1.5;
    }
    .card {
      width: 100%;
      max-width: 440px;
      background: var(--surface);
      border: 1px solid var(--border);
      border-radius: 12px;
      padding: 28px;
      box-shadow: 0 20px 50px rgba(0, 0, 0, 0.45);
    }
    .card-wide {
      max-width: 760px;
    }
    .brand {
      font-size: 0.78rem;
      font-weight: 700;
      letter-spacing: 0.08em;
      text-transform: uppercase;
      color: var(--accent);
      margin-bottom: 6px;
    }
    h1 {
      margin: 0 0 6px;
      font-size: 1.4rem;
      font-weight: 700;
    }
    h2 {
      margin: 20px 0 10px;
      font-size: 1.05rem;
      font-weight: 600;
    }
    .subtitle {
      margin: 0 0 20px;
      color: var(--muted);
      font-size: 0.92rem;
    }
    .alert {
      border-radius: 8px;
      padding: 10px 12px;
      margin-bottom: 16px;
      font-size: 0.9rem;
    }
    .alert-error {
      background: var(--danger-bg);
      border: 1px solid rgba(239, 68, 68, 0.4);
      color: #fecaca;
    }
    .alert-ok {
      background: var(--ok-bg);
      border: 1px solid rgba(34, 197, 94, 0.4);
      color: #bbf7d0;
    }
    label {
      display: block;
      font-size: 0.85rem;
      font-weight: 600;
      margin: 12px 0 4px;
    }
    input[type="text"], input[type="email"], input[type="password"] {
      width: 100%;
      padding: 10px 12px;
      border-radius: 8px;
      border: 1px solid var(--border);
      background: var(--surface-2);
      color: var(--text);
      font-size: 0.95rem;
    }
    input:focus {
      outline: 2px solid var(--accent);
      outline-offset: 1px;
    }
    .checkbox-row {
      display: flex;
      align-items: center;
      gap: 8px;
      margin-top: 12px;
      font-size: 0.9rem;
    }
    .checkbox-row label { margin: 0; font-weight: 500; }
    .btn {
      display: inline-flex;
      align-items: center;
      justify-content: center;
      gap: 6px;
      border: none;
      border-radius: 8px;
      padding: 10px 16px;
      font-size: 0.94rem;
      font-weight: 600;
      cursor: pointer;
      text-decoration: none;
      color: #ffffff;
      background: var(--btn-bg);
    }
    .btn:hover { background: var(--btn-hover); }
    .btn-full { width: 100%; margin-top: 18px; }
    .btn-secondary {
      background: var(--surface-2);
      border: 1px solid var(--border);
      color: var(--text);
    }
    .btn-secondary:hover { background: #2a303b; }
    .btn-small { padding: 5px 10px; font-size: 0.82rem; }
    .row {
      display: flex;
      flex-wrap: wrap;
      gap: 10px;
      align-items: center;
      justify-content: space-between;
    }
    .grid {
      display: grid;
      grid-template-columns: repeat(auto-fit, minmax(180px, 1fr));
      gap: 12px;
    }
    .section {
      margin-top: 22px;
      padding-top: 18px;
      border-top: 1px solid var(--border);
    }
    table {
      width: 100%;
      border-collapse: collapse;
      margin-top: 10px;
      font-size: 0.88rem;
    }
    th, td {
      text-align: left;
      padding: 8px 6px;
      border-bottom: 1px solid var(--border);
    }
    th { color: var(--muted); font-weight: 600; }
    .pill {
      display: inline-block;
      padding: 2px 8px;
      border-radius: 999px;
      font-size: 0.76rem;
      background: var(--surface-2);
      border: 1px solid var(--border);
    }
    .meta { color: var(--muted); font-size: 0.85rem; }
  </style>
</head>
<body>{{end}}

{{define "auth_hidden"}}{{if .Authorize.HasAuth}}
  <input type="hidden" name="has_auth" value="1">
  <input type="hidden" name="client_id" value="{{.Authorize.ClientID}}">
  <input type="hidden" name="redirect_uri" value="{{.Authorize.RedirectURI}}">
  <input type="hidden" name="response_type" value="{{.Authorize.ResponseType}}">
  <input type="hidden" name="scope" value="{{.Authorize.Scope}}">
  <input type="hidden" name="state" value="{{.Authorize.State}}">
  <input type="hidden" name="nonce" value="{{.Authorize.Nonce}}">
  <input type="hidden" name="code_challenge" value="{{.Authorize.CodeChallenge}}">
  <input type="hidden" name="code_challenge_method" value="{{.Authorize.CodeChallengeMethod}}">
{{end}}{{end}}

{{define "foot"}}</body></html>{{end}}

{{define "setup"}}
{{template "head" .}}
<main class="card">
  <div class="brand">CVEnhanced Identity</div>
  <h1>{{.Title}}</h1>
  <p class="subtitle">{{.Subtitle}}</p>
  {{if .Error}}<div class="alert alert-error" role="alert" data-testid="idp-error">{{.Error}}</div>{{end}}
  <form method="post" action="{{.BasePath}}/setup" data-testid="idp-setup-form">
    <input type="hidden" name="csrf_token" value="{{.CSRFToken}}">
    {{template "auth_hidden" .}}
    <label for="setup-username">Username</label>
    <input id="setup-username" name="username" type="text" required minlength="3" maxlength="64" autocomplete="username" placeholder="admin">
    <label for="setup-display-name">Display name</label>
    <input id="setup-display-name" name="display_name" type="text" required maxlength="100" autocomplete="name" placeholder="Site Owner">
    <label for="setup-email">Email (optional)</label>
    <input id="setup-email" name="email" type="email" maxlength="200" autocomplete="email" placeholder="owner@example.com">
    <label for="setup-password">Password (at least 8 characters)</label>
    <input id="setup-password" name="password" type="password" required minlength="8" autocomplete="new-password">
    <label for="setup-confirm">Confirm password</label>
    <input id="setup-confirm" name="confirm_password" type="password" required minlength="8" autocomplete="new-password">
    <button type="submit" class="btn btn-full" data-testid="idp-setup-submit">Create admin &amp; continue</button>
  </form>
</main>
{{template "foot" .}}
{{end}}

{{define "login"}}
{{template "head" .}}
<main class="card">
  <div class="brand">CVEnhanced Identity</div>
  <h1>{{.Title}}</h1>
  <p class="subtitle">{{.Subtitle}}</p>
  {{if .Error}}<div class="alert alert-error" role="alert" data-testid="idp-error">{{.Error}}</div>{{end}}
  {{if .Notice}}<div class="alert alert-ok" role="status" data-testid="idp-notice">{{.Notice}}</div>{{end}}
  <form method="post" action="{{.BasePath}}/login" data-testid="idp-login-form">
    <input type="hidden" name="csrf_token" value="{{.CSRFToken}}">
    {{template "auth_hidden" .}}
    <label for="login-username">Username</label>
    <input id="login-username" name="username" type="text" required autocomplete="username">
    <label for="login-password">Password</label>
    <input id="login-password" name="password" type="password" required autocomplete="current-password">
    <button type="submit" class="btn btn-full" data-testid="idp-login-submit">Sign in</button>
  </form>
</main>
{{template "foot" .}}
{{end}}

{{define "account"}}
{{template "head" .}}
<main class="card card-wide">
  <div class="row">
    <div>
      <div class="brand">CVEnhanced Identity</div>
      <h1>{{.Account.DisplayName}}</h1>
      <p class="subtitle" style="margin-bottom: 0;">@{{.Account.Username}}{{if .Account.Email}} · {{.Account.Email}}{{end}} · Groups: {{.Account.Groups}}</p>
    </div>
    <div class="row">
      {{if .AppURL}}<a href="{{.AppURL}}" class="btn btn-secondary">Open CVEnhanced</a>{{end}}
      <form method="post" action="{{.BasePath}}/logout" style="margin:0">
        <input type="hidden" name="csrf_token" value="{{.CSRFToken}}">
        <button type="submit" class="btn btn-secondary" data-testid="idp-account-logout">Sign out</button>
      </form>
    </div>
  </div>

  {{if .Error}}<div class="alert alert-error" style="margin-top:16px" role="alert" data-testid="idp-error">{{.Error}}</div>{{end}}
  {{if .Notice}}<div class="alert alert-ok" style="margin-top:16px" role="status" data-testid="idp-notice">{{.Notice}}</div>{{end}}

  <section class="section">
    <h2>Change password</h2>
    <form method="post" action="{{.BasePath}}/account/password" data-testid="idp-password-form">
      <input type="hidden" name="csrf_token" value="{{.CSRFToken}}">
      <div class="grid">
        <div>
          <label for="cur-pw">Current password</label>
          <input id="cur-pw" name="current_password" type="password" required autocomplete="current-password">
        </div>
        <div>
          <label for="new-pw">New password</label>
          <input id="new-pw" name="new_password" type="password" required minlength="8" autocomplete="new-password">
        </div>
        <div>
          <label for="conf-pw">Confirm new password</label>
          <input id="conf-pw" name="confirm_password" type="password" required minlength="8" autocomplete="new-password">
        </div>
      </div>
      <button type="submit" class="btn" style="margin-top:14px" data-testid="idp-password-submit">Update password</button>
    </form>
  </section>

  {{if .Account.IsAdmin}}
  <section class="section">
    <h2>Users</h2>
    <table>
      <thead>
        <tr>
          <th>Username</th>
          <th>Display name</th>
          <th>Groups</th>
          <th>Status</th>
          <th>Action</th>
        </tr>
      </thead>
      <tbody>
        {{range .Account.Users}}
        <tr>
          <td>{{.Username}}{{if .IsAdmin}} <span class="pill">Admin</span>{{end}}</td>
          <td>{{.DisplayName}}</td>
          <td class="meta">{{.Groups}}</td>
          <td>{{if .Disabled}}<span class="pill">Disabled</span>{{else}}<span class="pill">Active</span>{{end}}</td>
          <td>
            {{if not .IsSelf}}
            <form method="post" action="{{$.BasePath}}/account/users/{{.ID}}/status" style="margin:0">
              <input type="hidden" name="csrf_token" value="{{$.CSRFToken}}">
              <input type="hidden" name="disabled" value="{{if .Disabled}}false{{else}}true{{end}}">
              <button type="submit" class="btn btn-secondary btn-small">{{if .Disabled}}Enable{{else}}Disable{{end}}</button>
            </form>
            {{else}}
            <span class="meta">Current</span>
            {{end}}
          </td>
        </tr>
        {{end}}
      </tbody>
    </table>

    <h2 style="margin-top:22px">Add user</h2>
    <form method="post" action="{{.BasePath}}/account/users" data-testid="idp-create-user-form">
      <input type="hidden" name="csrf_token" value="{{.CSRFToken}}">
      <div class="grid">
        <div>
          <label for="new-user-name">Username</label>
          <input id="new-user-name" name="username" type="text" required minlength="3" maxlength="64">
        </div>
        <div>
          <label for="new-user-display">Display name</label>
          <input id="new-user-display" name="display_name" type="text" required maxlength="100">
        </div>
        <div>
          <label for="new-user-email">Email (optional)</label>
          <input id="new-user-email" name="email" type="email" maxlength="200">
        </div>
        <div>
          <label for="new-user-pw">Password</label>
          <input id="new-user-pw" name="password" type="password" required minlength="8">
        </div>
      </div>
      <div class="checkbox-row">
        <input id="new-user-admin" name="is_admin" type="checkbox" value="1">
        <label for="new-user-admin">IdP administrator (can manage users)</label>
      </div>
      <button type="submit" class="btn" style="margin-top:14px" data-testid="idp-create-user-submit">Create user</button>
    </form>
  </section>
  {{end}}
</main>
{{template "foot" .}}
{{end}}

{{define "logout"}}
{{template "head" .}}
<main class="card">
  <div class="brand">CVEnhanced Identity</div>
  <h1>{{.Title}}</h1>
  <p class="subtitle">{{.Subtitle}}</p>
  {{if .RedirectBack}}
  <form method="post" action="{{.BasePath}}/logout">
    <input type="hidden" name="csrf_token" value="{{.CSRFToken}}">
    <input type="hidden" name="post_logout_redirect_uri" value="{{.RedirectBack}}">
    <button type="submit" class="btn btn-full" data-testid="idp-logout-confirm">Sign out</button>
  </form>
  {{else}}
  <a href="{{.BasePath}}/login" class="btn btn-full">Sign in again</a>
  {{end}}
</main>
{{template "foot" .}}
{{end}}

{{define "error"}}
{{template "head" .}}
<main class="card">
  <div class="brand">CVEnhanced Identity</div>
  <h1>{{.Title}}</h1>
  <div class="alert alert-error" role="alert" data-testid="idp-error">{{.Error}}</div>
  <a href="{{.BasePath}}/login" class="btn btn-secondary">Back to sign-in</a>
</main>
{{template "foot" .}}
{{end}}
`))
