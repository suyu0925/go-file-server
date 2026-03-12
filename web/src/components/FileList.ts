export function renderFileList(): string {
  return `
    <div id="file-list-container">
      <div class="glass rounded-[2.5rem] overflow-hidden">
        <div class="overflow-x-hidden">
          <table class="w-full text-left border-collapse table-fixed">
            <thead>
              <tr class="border-bottom border-black/[0.05] text-slate-400 text-xs font-bold uppercase tracking-widest">
                <th class="px-4 md:px-8 py-6 w-12 md:w-20">
                  <div class="w-5 h-5 rounded border border-slate-300 flex items-center justify-center cursor-pointer"
                       onclick="window.app().toggleAll()">
                    <div class="w-3 h-3 rounded-sm transition-colors" :class="allSelected() ? 'bg-blue-500' : ''"></div>
                  </div>
                </th>
                <th class="px-2 md:px-4 py-6">文件名</th>
                <th class="px-4 py-6 w-24 hidden md:table-cell">大小</th>
                <th class="px-4 py-6 w-40 hidden lg:table-cell">修改时间</th>
                <th class="px-4 md:px-8 py-6 w-24 md:w-32 text-right">操作</th>
              </tr>
            </thead>
            <tbody class="divide-y divide-black/[0.03]">
              <template x-if="isLoading">
                <template x-for="i in 3">
                  <tr>
                    <td class="px-4 md:px-8 py-6"><div class="w-5 h-5 bg-slate-100 rounded animate-pulse"></div></td>
                    <td class="px-2 md:px-4 py-6"><div class="h-6 bg-slate-100 rounded w-full animate-pulse"></div></td>
                    <td class="px-4 py-6 hidden md:table-cell"><div class="h-6 bg-slate-100 rounded w-16 animate-pulse"></div></td>
                    <td class="px-4 py-6 hidden lg:table-cell"><div class="h-6 bg-slate-100 rounded w-32 animate-pulse"></div></td>
                    <td class="px-4 md:px-8 py-6"><div class="h-10 bg-slate-100 rounded-full w-16 md:w-24 ml-auto animate-pulse"></div></td>
                  </tr>
                </template>
              </template>
              <template x-if="!isLoading && files.length === 0">
                <tr>
                  <td colspan="5" class="px-8 py-20 text-center">
                    <div class="flex flex-col items-center space-y-4 text-slate-400">
                      <i data-lucide="inbox" class="w-12 h-12 opacity-20"></i>
                      <p class="text-lg font-medium">暂无文件</p>
                    </div>
                  </td>
                </tr>
              </template>
              <template x-for="file in files" :key="file.name">
                <tr class="group hover:bg-black/[0.01] transition-colors">
                  <td class="px-4 md:px-8 py-6">
                    <div class="w-5 h-5 rounded border cursor-pointer flex items-center justify-center transition-colors"
                         :class="selectedFiles.includes(file.name) ? 'bg-blue-500 border-blue-500' : 'border-slate-300 bg-white'"
                         onclick="window.app().toggleFile('${' + "file.name" + '}')">
                      <i data-lucide="check" class="w-3 h-3 text-white" x-show="selectedFiles.includes(file.name)"></i>
                    </div>
                  </td>
                  <td class="px-2 md:px-4 py-6 overflow-hidden">
                    <div class="flex items-center space-x-2 md:space-x-3">
                      <div class="p-2 bg-slate-100 rounded-lg text-slate-500 group-hover:bg-white group-hover:shadow-sm transition-all flex-shrink-0">
                        <i data-lucide="file-text" class="w-4 h-4"></i>
                      </div>
                      <span class="font-semibold truncate w-full" x-text="file.name"></span>
                    </div>
                  </td>
                  <td class="px-4 py-6 hidden md:table-cell text-slate-500 font-medium text-sm" x-text="formatSize(file.size)"></td>
                  <td class="px-4 py-6 hidden lg:table-cell text-slate-400 text-sm font-medium" x-text="formatDate(file.modTime)"></td>
                  <td class="px-4 md:px-8 py-6 text-right">
                    <div class="flex items-center justify-end space-x-1 md:space-x-2">
                      <a :href="'/fs/' + file.name" target="_blank" class="p-2 hover:bg-blue-50 text-blue-500 rounded-full transition-colors" title="预览">
                        <i data-lucide="eye" class="w-4 h-4"></i>
                      </a>
                      <a :href="'/fs/' + file.name" :download="file.name" class="p-2 hover:bg-blue-50 text-blue-500 rounded-full transition-colors" title="下载">
                        <i data-lucide="download" class="w-4 h-4"></i>
                      </a>
                    </div>
                  </td>
                </tr>
              </template>
            </tbody>
          </table>
        </div>
      </div>
    </div>
  `
}
