type Filter = Record<string, string | number | undefined>;

// qk names every query the console caches; each key starts with its own
// first segment and holds one shape of data.
export const qk = {
  config: () => ["config"] as const,
  wardCallback: () => ["ward-callback"] as const,
  me: (session: string) => ["me", session] as const,
  appSettings: (app: string) => ["app-settings", app] as const,
  appKeys: (app: string) => ["app-keys", app] as const,
  webhook: (app: string) => ["webhook", app] as const,
  wordList: (app: string) => ["word-list", app] as const,
  overview: (app: string) => ["overview", app] as const,
  queue: (app: string) => ["queue", app] as const,
  cases: (app: string, filter: Filter) => ["cases", app, filter] as const,
  case: (app: string, id: string) => ["case", app, id] as const,
  caseReports: (app: string, id: string) => ["case-reports", app, id] as const,
  posts: (app: string, filter: Filter) => ["posts", app, filter] as const,
  post: (app: string, id: string) => ["post", app, id] as const,
  postComments: (app: string, id: string) => ["post-comments", app, id] as const,
  comments: (app: string, filter: Filter) => ["comments", app, filter] as const,
  comment: (app: string, id: string) => ["comment", app, id] as const,
  activity: (app: string, user: string) => ["activity", app, user] as const,
  downOf: (app: string, user: string) => ["down-of", app, user] as const,
  userReports: (app: string, user: string) => ["user-reports", app, user] as const,
  audit: (filter: Filter) => ["audit", filter] as const,
  history: (app: string, id: string) => ["history", app, id] as const,
};
