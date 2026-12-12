package proto

// PushKinds are what a device asks to be told about.
type PushKinds struct {
	Waiting  bool `json:"waiting"`
	Finished bool `json:"finished"`
	Error    bool `json:"error"`
	// Helpers is a helper finishing, which Finished covers as well.
	Helpers bool `json:"helpers,omitempty"`
}

// PushDevice is a device that takes push notifications.
type PushDevice struct {
	ID    string    `json:"id"`
	Name  string    `json:"name"`
	Kinds PushKinds `json:"kinds"`
}

// PushStatus is what push.status answers. Key is the VAPID public key a
// browser subscribes with, empty when this machine cannot send pushes.
type PushStatus struct {
	Key     string       `json:"key"`
	Self    string       `json:"self"` // this connection's device, empty on the machine itself
	Devices []PushDevice `json:"devices"`
}

// PushShowingParams is the sessions a window has on screen while its page is
// in view, none otherwise. A session someone is looking at is not pushed.
type PushShowingParams struct {
	Sessions []string `json:"sessions"`
}

// PushSubscribeParams stores this device's subscription.
type PushSubscribeParams struct {
	Endpoint string    `json:"endpoint"`
	Kinds    PushKinds `json:"kinds"`
}

// PushSetParams changes what a subscribed device is told about.
type PushSetParams struct {
	ID    string    `json:"id"`
	Kinds PushKinds `json:"kinds"`
}
