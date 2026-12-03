// A Bookwarehouse audiobook connection's settings: the server's base URL, the
// HTTP opt-in and its API key. The server stores base_url and api_key as the
// ebook connection does; this form sends them as plugin_config and
// credentials, like the audiobook plugin's settings.
export interface BookwarehouseAudiobookValues {
  baseUrl: string;
  allowHttp: boolean;
  apiKey: string;
}

export function bookwarehouseAudiobookValues(
  config?: Record<string, unknown>,
): BookwarehouseAudiobookValues {
  return {
    baseUrl: typeof config?.base_url === "string" ? config.base_url : "",
    allowHttp: config?.allow_http === true,
    apiKey: "",
  };
}

export function bookwarehouseAudiobookInput(values: BookwarehouseAudiobookValues): {
  plugin_config: Record<string, string | boolean>;
  credentials: Record<string, string>;
} {
  return {
    plugin_config: { base_url: values.baseUrl.trim(), allow_http: values.allowHttp },
    // An empty key keeps the saved one while the base URL is unchanged.
    credentials: values.apiKey ? { api_key: values.apiKey } : {},
  };
}
