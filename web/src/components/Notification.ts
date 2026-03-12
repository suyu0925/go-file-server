export function renderNotification(): string {
  return `
    <div id="notification-container">
      <template x-if="notification">
        <div x-transition class="fixed top-6 left-1/2 -translate-x-1/2 z-[100] px-6 py-3 rounded-2xl shadow-2xl font-semibold text-sm flex items-center space-x-2 border glass"
             :class="notification.type === 'success' ? 'border-green-100 text-green-600' : 'border-red-100 text-red-600'">
          <div class="w-2 h-2 rounded-full" :class="notification.type === 'success' ? 'bg-green-500' : 'bg-red-500'"></div>
          <span x-text="notification.message"></span>
        </div>
      </template>
    </div>
  `
}
