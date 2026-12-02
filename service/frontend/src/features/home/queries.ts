import { useQuery } from '@tanstack/react-query';
import { api, call } from '@/shared/api/client';

/** When the main CV was last saved (null while it is still the sample), for its home card. */
export function useMainCvUpdatedAt() {
  return useQuery({
    queryKey: ['candidate', 'cv', 'summary'],
    queryFn: async () => {
      const cv = await call(api.GET('/api/v1/cv'));
      return cv.is_sample ? null : cv.updated_at;
    },
  });
}
