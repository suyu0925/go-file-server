export function renderActionToolbar(): string {
  return `
    <div id="action-toolbar-container">
      <div x-show="selectedFiles.length > 0" x-transition
           class="fixed bottom-10 left-1/2 -translate-x-1/2 z-50 glass px-6 py-4 rounded-full shadow-2xl flex items-center space-x-6 min-w-[300px]">
        <div class="flex items-center space-x-2 border-r border-black/[0.05] pr-6">
          <span class="text-sm font-semibold">已选 <span x-text="selectedFiles.length"></span> 项</span>
          <button onclick="window.app().selectedFiles = []; window.app().updateFileList(); window.app().updateActionToolbar()" class="text-xs text-blue-500 font-bold hover:underline">取消</button>
        </div>
        <button onclick="window.app().handleCompress()" :disabled="isCompressing"
                class="bg-blue-500 text-white px-6 py-2 rounded-full text-sm font-semibold flex items-center space-x-2 shadow-lg shadow-blue-100 disabled:opacity-50 hover:bg-blue-600 transition-all">
          <i data-lucide="file-archive" class="w-4 h-4" x-show="!isCompressing"></i>
          <i data-lucide="refresh-cw" class="w-4 h-4 animate-spin" x-show="isCompressing"></i>
          <span>压缩并归档</span>
        </button>
      </div>
    </div>
  `
}
