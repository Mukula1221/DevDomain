package edge

import (
	"devdomain/internal/config"
)

// services 是常見的 port 通常是什麼服務。
var services = map[int]string{
	21: "FTP", 22: "SSH", 25: "SMTP", 53: "DNS", 123: "NTP", 143: "IMAP", 389: "LDAP", 465: "SMTP", 514: "Syslog", 587: "SMTP", 636: "LDAP", 993: "IMAP",
	1025: "SMTP", 1433: "SQL Server", 1521: "Oracle", 1812: "RADIUS", 1883: "MQTT", 2181: "ZooKeeper", 2379: "etcd", 3306: "MySQL", 3389: "RDP",
	4222: "NATS", 5060: "SIP", 5432: "PostgreSQL", 5671: "RabbitMQ", 5672: "RabbitMQ", 5900: "VNC", 6379: "Redis", 7687: "Neo4j", 8086: "InfluxDB", 8883: "MQTT",
	9042: "Cassandra", 9092: "Kafka", 9200: "Elasticsearch", 10250: "Kubernetes", 11211: "Memcached", 25565: "Minecraft", 26257: "CockroachDB", 27015: "Steam", 27017: "MongoDB", 50051: "gRPC",
}

// ServiceOf 從目標的 port 猜是什麼服務，猜不出來再看自己開的 port。都看不出來是空白。
func ServiceOf(f config.Forward) string {
	for _, raw := range f.Targets {
		if t, err := config.ParseEndpoint(raw); err == nil && services[t.Port] != "" {
			return services[t.Port]
		}
	}
	return services[f.Port]
}
