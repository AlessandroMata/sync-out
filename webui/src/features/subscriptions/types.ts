export type Subscription = {
  id: string;
  name: string;
  source_type: "remote" | "local" | "nordvpn";
  url: string;
  content: string;
  private_key_configured: boolean;
  country_id: number;
  max_connections: number;
  update_interval: string;
  node_count: number;
  healthy_node_count: number;
  ephemeral: boolean;
  incremental_alive_nodes: boolean;
  chain_proxy: boolean;
  chain_relay: boolean;
  ephemeral_node_evict_delay: string;
  enabled: boolean;
  default_routing_disabled: boolean;
  tipo: string;
  provedor: string;
  created_at: string;
  last_checked?: string;
  last_updated?: string;
  last_error?: string;
};

export type PageResponse<T> = {
  items: T[];
  total: number;
  limit: number;
  offset: number;
};

export type SubscriptionCreateInput = {
  name: string;
  source_type?: "remote" | "local" | "nordvpn";
  url?: string;
  content?: string;
  private_key?: string;
  country_id?: number;
  max_connections?: number;
  update_interval?: string;
  enabled?: boolean;
  default_routing_disabled?: boolean;
  tipo?: string;
  provedor?: string;
  ephemeral?: boolean;
  incremental_alive_nodes?: boolean;
  chain_proxy?: boolean;
  chain_relay?: boolean;
  ephemeral_node_evict_delay?: string;
};

export type SubscriptionUpdateInput = {
  name?: string;
  url?: string;
  content?: string;
  private_key?: string;
  country_id?: number;
  max_connections?: number;
  update_interval?: string;
  enabled?: boolean;
  default_routing_disabled?: boolean;
  tipo?: string;
  ephemeral?: boolean;
  incremental_alive_nodes?: boolean;
  chain_proxy?: boolean;
  chain_relay?: boolean;
  ephemeral_node_evict_delay?: string;
};
