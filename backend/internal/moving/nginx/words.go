package nginx

import (
	"regexp"
	"strings"
)

// known 是有對應到的指令，由各自的程式處理。
var known = words(`server_name listen location return rewrite if set upstream server http include
	proxy_pass grpc_pass fastcgi_pass uwsgi_pass scgi_pass memcached_pass root alias index try_files autoindex internal default_type
	proxy_set_header grpc_set_header add_header proxy_hide_header fastcgi_hide_header fastcgi_param
	proxy_connect_timeout proxy_read_timeout fastcgi_connect_timeout fastcgi_read_timeout grpc_connect_timeout grpc_read_timeout
	client_max_body_size gzip auth_basic auth_basic_user_file error_page proxy_intercept_errors fastcgi_intercept_errors
	proxy_ssl_verify proxy_next_upstream proxy_redirect map`)

// quiet 是在這裡用不到的：憑證、記錄、效能，還有 Caddy 自己會處理的。只列出名稱，不當成沒有加進來。
var quiet = words(`user pid worker_processes worker_connections worker_rlimit_nofile worker_cpu_affinity error_log access_log log_format log_not_found open_log_file_cache
	events multi_accept use daemon master_process load_module pcre_jit thread_pool timer_resolution env
	sendfile sendfile_max_chunk tcp_nopush tcp_nodelay aio directio output_buffers postpone_output reset_timedout_connection
	keepalive_timeout keepalive_requests keepalive_disable keepalive_time keepalive lingering_close lingering_time lingering_timeout send_timeout
	client_body_buffer_size client_body_timeout client_body_temp_path client_header_buffer_size client_header_timeout large_client_header_buffers
	types types_hash_max_size types_hash_bucket_size server_names_hash_bucket_size server_names_hash_max_size variables_hash_max_size variables_hash_bucket_size
	map_hash_bucket_size map_hash_max_size server_tokens charset charset_types override_charset etag if_modified_since merge_slashes server_name_in_redirect port_in_redirect absolute_redirect
	open_file_cache open_file_cache_valid open_file_cache_min_uses open_file_cache_errors resolver resolver_timeout zone
	http2 http3 http3_hq quic_retry quic_gso http2_push_preload http2_max_concurrent_streams http2_chunk_size
	ssl ssl_certificate ssl_certificate_key ssl_protocols ssl_ciphers ssl_prefer_server_ciphers ssl_session_cache ssl_session_timeout ssl_session_tickets ssl_session_ticket_key
	ssl_dhparam ssl_ecdh_curve ssl_stapling ssl_stapling_verify ssl_trusted_certificate ssl_buffer_size ssl_early_data ssl_reject_handshake
	gzip_types gzip_vary gzip_proxied gzip_comp_level gzip_min_length gzip_buffers gzip_http_version gzip_disable gzip_static gunzip
	proxy_http_version proxy_buffering proxy_buffers proxy_buffer_size proxy_busy_buffers_size proxy_request_buffering proxy_max_temp_file_size proxy_temp_file_write_size proxy_temp_path
	proxy_send_timeout proxy_cache_bypass proxy_no_cache proxy_ssl_server_name proxy_ssl_name proxy_ssl_protocols proxy_ssl_ciphers proxy_ssl_session_reuse proxy_headers_hash_max_size proxy_headers_hash_bucket_size
	proxy_next_upstream_timeout proxy_next_upstream_tries proxy_socket_keepalive proxy_pass_request_headers proxy_pass_request_body
	fastcgi_buffers fastcgi_buffer_size fastcgi_busy_buffers_size fastcgi_buffering fastcgi_send_timeout fastcgi_split_path_info fastcgi_index fastcgi_keep_conn fastcgi_request_buffering fastcgi_temp_file_write_size
	grpc_send_timeout grpc_buffer_size stub_status`)

func words(text string) map[string]bool {
	out := map[string]bool{}
	for _, w := range strings.Fields(text) {
		out[w] = true
	}
	return out
}

// files 是大家都一樣的檔案，不用看內容。
var files = words("mime.types fastcgi_params fastcgi.conf proxy_params uwsgi_params scgi_params fastcgi-php.conf")

// automatic 是 Caddy 本來就會送的，或跟 WebSocket 有關、它自己會處理的。
var automatic = words("x-forwarded-for x-forwarded-proto x-forwarded-host upgrade connection")

// placeholders 是 nginx 的變數在 Caddy 叫什麼。
var placeholders = map[string]string{
	"host": "{host}", "server_name": "{host}", "http_host": "{hostport}", "remote_addr": "{client_ip}", "scheme": "{scheme}",
	"request_uri": "{uri}", "uri": "{path}", "document_uri": "{path}", "args": "{query}", "query_string": "{query}",
	"request_method": "{method}", "request_id": "{http.request.uuid}", "server_port": "{port}",
}

var variableRE = regexp.MustCompile(`\$(\w+|\{\w+\})`)

// translate 把內容裡的變數換成 Caddy 的寫法。有不認得的就回傳 false。
func translate(text string) (string, bool) {
	ok := true
	out := variableRE.ReplaceAllStringFunc(text, func(v string) string {
		name := strings.Trim(v[1:], "{}")
		if p, found := placeholders[name]; found {
			return p
		}
		for prefix, p := range map[string]string{"http_": "header.", "arg_": "query.", "cookie_": "cookie."} {
			if rest, found := strings.CutPrefix(name, prefix); found && rest != "" {
				if prefix == "http_" {
					rest = headerName(rest)
				}
				return "{" + p + rest + "}"
			}
		}
		ok = false
		return v
	})
	return out, ok
}

// headerName 把 x_user 變成 X-User。
func headerName(name string) string {
	parts := strings.Split(name, "_")
	for i, p := range parts {
		if p != "" {
			parts[i] = strings.ToUpper(p[:1]) + p[1:]
		}
	}
	return strings.Join(parts, "-")
}
