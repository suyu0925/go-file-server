export function renderFooter(): string {
  return `
    <footer class="pt-10 pb-20 border-t border-black/[0.05] flex flex-col md:flex-row items-center justify-center text-slate-400 text-sm font-medium space-y-4 md:space-y-0">
      <div class="flex items-center space-x-2">
        <span>&copy; 2024</span>
        <span class="w-1 h-1 rounded-full bg-slate-300"></span>
        <span>极简文件服务</span>
      </div>
    </footer>
  `
}
