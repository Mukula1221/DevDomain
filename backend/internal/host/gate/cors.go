package gate

import "devdomain/internal/cors"

// isLocalOrigin 只認這台電腦上的網址，還有接到專案的網域，例如 shop.test。
func (g *Gate) isLocalOrigin(origin string) bool {
	host, local := cors.Host(origin)
	return local || (host != "" && g.registry.Linked(host))
}
