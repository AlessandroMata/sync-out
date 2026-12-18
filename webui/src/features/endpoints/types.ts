export type EndpointStatus = "active" | "starting" | "inactive" | "error" | string;

export type Endpoint = {
  id: string;
  port: number;
  enabled: boolean;
  allow_management: boolean;
  allow_proxy: boolean;
  require_proxy_auth_info: boolean;
  allow_http_forward: boolean;
  allow_http_reverse: boolean;
  allow_socks5: boolean;
  allowed_cidrs: string[];
  blocked_connections: number;
  source: "environment" | "database" | string;
  read_only: boolean;
  status: EndpointStatus;
  last_error?: string;
  created_at?: string;
  updated_at?: string;
};

export type EndpointInput = {
  port: number;
  enabled: boolean;
  allow_management: boolean;
  allow_proxy: boolean;
  require_proxy_auth_info: boolean;
  allow_http_forward: boolean;
  allow_http_reverse: boolean;
  allow_socks5: boolean;
  allowed_cidrs: string[];
};

export type EndpointPatch = Partial<EndpointInput>;

export type EndpointListResponse = {
  items: Endpoint[];
  total: number;
  limit: number;
  offset: number;
};
