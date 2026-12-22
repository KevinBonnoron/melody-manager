export interface ServerConfig {
  listenAddr: string;
  publicUrl: string;
  cacheDir: string;
  cacheMaxFiles: number;
  cacheMaxSize: number;
  registrationAllowed: boolean;
  oidcRegistrationAllowed: boolean;
}

export interface OidcSettings {
  enabled: boolean;
  displayName: string;
  issuer: string;
  clientId: string;
  hasSecret: boolean;
}

export type OidcSettingsUpdate = Omit<OidcSettings, 'hasSecret'> & { clientSecret?: string };

export type ConfigResponse = Partial<ServerConfig> & { registrationAllowed: boolean; path?: string };
