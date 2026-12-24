package main

// ServerInfo / RegistrationData mirror the Swift Decodable models.

type RegistrationData struct {
	Key         *string `json:"key,omitempty"`
	DeviceKey   *string `json:"device_key,omitempty"`
	DeviceToken *string `json:"device_token,omitempty"`
	StreamToken *string `json:"stream_token,omitempty"`
	Platform    *string `json:"platform,omitempty"`
	AppID       *string `json:"app_id,omitempty"`
	ProviderID  *string `json:"provider_id,omitempty"`
}

type ServerInfo struct {
	Version             *string  `json:"version,omitempty"`
	Build               *string  `json:"build,omitempty"`
	Arch                *string  `json:"arch,omitempty"`
	Commit              *string  `json:"commit,omitempty"`
	Devices             *int     `json:"devices,omitempty"`
	Providers           []string `json:"providers,omitempty"`
	DeviceSchemaVersion *int     `json:"device_schema_version,omitempty"`
	ActiveDevices       *int     `json:"active_devices,omitempty"`
	InvalidDevices      *int     `json:"invalid_devices,omitempty"`
}
