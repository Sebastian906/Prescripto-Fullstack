import { MetricsService } from 'src/shared/metrics/metrics.service';

describe('MetricsService', () => {
  it('renders Prometheus text with the required metric families', async () => {
    const service = new MetricsService();
    service.httpRequests.inc({
      method: 'GET',
      route: '/metrics',
      status: '200',
    });
    const body = await service.render();
    expect(service.contentType).toContain('text/plain');
    expect(body).toContain('# HELP http_requests_total');
    expect(body).toContain('# HELP http_request_duration_seconds');
    expect(body).toContain('# HELP suggest_latency_seconds');
    expect(body).toContain('# HELP mongo_errors_total');
    expect(body).toContain('# HELP process_cpu_user_seconds_total');
  });
});
