/* global Alpine, App */
function printPage() {
  return {
    loading: true,
    jobs: [],
    filter: '',
    retrying: {},
    timer: null,

    init() {
      this.load();
      this.timer = setInterval(() => {
        if (document.hidden) return;
        const active = this.jobs.some((j) => j.status === 'queued' || j.status === 'sent');
        if (active || !this.loading) this.load(true);
      }, 3000);
      window.addEventListener('beforeunload', () => { if (this.timer) clearInterval(this.timer); });
    },

    async load(silent) {
      if (!silent) this.loading = true;
      try {
        const qs = new URLSearchParams();
        if (this.filter) qs.set('status', this.filter);
        qs.set('limit', '200');
        this.jobs = await App.api('GET', '/api/print-jobs?' + qs.toString());
      } catch (e) {
        if (!silent) App.toast('加载打印记录失败：' + e.message, 'error');
      } finally {
        this.loading = false;
      }
    },

    setFilter(f) {
      this.filter = f;
      this.load();
    },

    statusOf(s) { return App.statusOf(s); },
    fmt(iso) { return App.fmtDate(iso, true); },

    async retry(job) {
      if (this.retrying[job.id]) return;
      this.retrying[job.id] = true;
      try {
        await App.api('POST', '/api/print-jobs/' + job.id + '/retry', {});
        App.toast('已创建新的打印任务', 'success');
        await this.load();
      } catch (e) {
        App.toast('重试失败：' + e.message, 'error');
      } finally {
        this.retrying[job.id] = false;
      }
    }
  };
}
window.printPage = printPage;
