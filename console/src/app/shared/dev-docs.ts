import { computed, Signal } from '@angular/core';
import { httpResource } from '@angular/common/http';
import { Edition } from '../api.service';

// Where one of the gateway's APIs for services is described: the developer
// docs of the data plane, beside the routes' own contracts, since the people
// who read it are the ones writing those services. The console keeps the
// switches and says where the description is.
//
// Called from a field initialiser (it reads the edition once). Empty until
// the data plane's address is known: a link to nowhere is not drawn.
export function devDocsUrl(api: 'scheduler' | 'notifications' | 'mail' | 'identity'): Signal<string> {
  const edition = httpResource<Edition>(() => '/api/edition');
  return computed(() => {
    const origin = edition.value()?.dataOrigin;
    return origin ? `${origin}/meerkat/apidocs/#internal/${api}` : '';
  });
}
