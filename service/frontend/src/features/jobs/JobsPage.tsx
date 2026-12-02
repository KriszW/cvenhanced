import type { JSX } from 'react';
import { useSearchParams } from 'react-router';
import { AddListing } from './AddListing';
import { ListingDetail } from './ListingDetail';
import { ListingsOverview } from './ListingsOverview';

/**
 * The jobs feature is one route (/jobs); its pages are chosen by the address: ?listing=<id> is a
 * listing, ?new=1 the "Add listing" form, anything else the list (?view=board for the board).
 */
export default function JobsPage(): JSX.Element {
  const [params] = useSearchParams();
  const listing = params.get('listing');
  if (params.has('new')) return <AddListing />;
  if (listing) return <ListingDetail key={listing} id={listing} />;
  return <ListingsOverview />;
}
