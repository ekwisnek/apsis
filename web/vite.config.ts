import { defineConfig } from 'vite';
import { viteStaticCopy } from 'vite-plugin-static-copy';
export default defineConfig({
 define: { CESIUM_BASE_URL: JSON.stringify('/cesium/') },
 plugins: [viteStaticCopy({targets: [...['Workers','ThirdParty','Assets','Widgets'].map(dir=>({src:`node_modules/cesium/Build/Cesium/${dir}`,dest:'cesium'})),{src:'node_modules/flag-icons/flags/4x3/*.svg',dest:'flags'},{src:'node_modules/flag-icons/LICENSE',dest:'flags',rename:'LICENSE.txt'}]})],
 build: {outDir:'../internal/server/dist',emptyOutDir:true,chunkSizeWarningLimit:2000},
 server: {proxy:{'/api':'http://localhost:8080'}}
});
