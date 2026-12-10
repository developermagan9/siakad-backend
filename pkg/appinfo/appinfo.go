package appinfo

// AppInfo holds build and runtime metadata exposed by service-status endpoints.
type AppInfo struct {
	Version    string `json:"version"`
	Tag        string `json:"tag"`
	HashCommit string `json:"hashCommit"`
	BuildTime  string `json:"buildTime"`
	AppName    string `json:"appName"`
	AppDesc    string `json:"appDesc"`
}
