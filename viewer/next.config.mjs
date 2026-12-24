/**
 * Next.js config for ukar-viewer.
 *
 * The viewer is a thin BFF client of ukar-core; it holds no business logic.
 * `reactStrictMode` is on to surface effect/lifecycle issues early.
 */
/** @type {import('next').NextConfig} */
const nextConfig = {
  reactStrictMode: true,
};

export default nextConfig;
