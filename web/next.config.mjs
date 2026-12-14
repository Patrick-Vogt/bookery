// Production is a static export that the Go server serves on the same origin as
// the API. In development, Next proxies /api so it is still a single origin.
const dev = process.env.NODE_ENV === "development";

export default dev
  ? {
      skipTrailingSlashRedirect: true,
      rewrites: async () => [{ source: "/api/:path*", destination: "http://127.0.0.1:8080/api/:path*" }],
    }
  : { output: "export", trailingSlash: true };
