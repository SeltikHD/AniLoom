//go:build legacy_discord

package discord

import "github.com/tr1xem/go-discordrpc/client"

type legacyRPC struct {
	*client.Client
}

func buildRPCClient(id string) rpcClient {
	if id == "" {
		return nil
	}
	return &legacyRPC{Client: client.NewClient(id)}
}

func (l *legacyRPC) SetActivity(a activity) error {
	presence := client.Activity{
		Type: a.Type, Name: a.Name, Details: a.Details, State: a.State,
		LargeImage: a.LargeImage, LargeText: a.LargeText, SmallImage: a.SmallImage, SmallText: a.SmallText,
	}
	if a.Timestamps != nil {
		presence.Timestamps = &client.Timestamps{Start: a.Timestamps.Start, End: a.Timestamps.End}
	}
	for _, b := range a.Buttons {
		presence.Buttons = append(presence.Buttons, &client.Button{Label: b.Label, Url: b.Url})
	}
	return l.Client.SetActivity(presence)
}
