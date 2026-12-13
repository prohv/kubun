export default {
  'apps/web/**/*.{ts,tsx}': ['pnpm --filter web exec eslint --fix'],
}
