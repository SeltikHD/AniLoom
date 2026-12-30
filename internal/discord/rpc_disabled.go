//go:build !legacy_discord

package discord

func buildRPCClient(string) rpcClient {
	return nil
}
