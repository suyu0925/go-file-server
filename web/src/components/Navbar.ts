export function renderNavbar(): string {
  return `
    <nav class="sticky top-0 z-50 glass">
      <div class="max-w-[1600px] mx-auto px-6 h-16 flex items-center justify-between">
        <div class="flex items-center space-x-3">
          <div class="bg-blue-500 p-2 rounded-xl text-white shadow-lg shadow-blue-200">
            <i data-lucide="folder" class="w-5 h-5"></i>
          </div>
          <h1 class="text-xl font-bold tracking-tight">极简文件服务</h1>
        </div>
        <button onclick="window.app().fetchFiles()" class="p-2 hover:bg-black/5 rounded-full transition-colors" :class="isLoading ? 'animate-spin' : ''">
          <i data-lucide="refresh-cw" class="w-5 h-5"></i>
        </button>
      </div>
    </nav>
  `
}
