import { ApiError, TransportError } from './api/contract';
import type { ApiErrorBody, ValidationIssue } from './api/contract';

export type FailureKind = 'input' | 'criteria' | 'model' | 'conflict';

export type FailureResolution =
  | 'none'
  | 'edit-brief'
  | 'retry'
  | 'regenerate-content'
  | 'new-campaign';

export interface Failure {
  kind: FailureKind;
  code: string;
  title: string;
  message: string;
  resolution: FailureResolution;
  issues: ValidationIssue[];
  unsupportedCriteria: string[];
  // True when the request may have changed the campaign on the server.
  isOutcomeUnknown: boolean;
}

type FailureText = Pick<Failure, 'kind' | 'message' | 'resolution'> & { title?: string };

const KIND_TITLES: Record<FailureKind, string> = {
  input: 'Girdi hatalı',
  criteria: 'Kriter eksik',
  model: 'Model hata verdi, tekrar deneyin',
  conflict: 'Kampanya çakışması',
};

const SERVER_TITLE = 'Sunucu yanıt veremedi, tekrar deneyin';

function describeBody(body: ApiErrorBody): FailureText {
  switch (body.error) {
    case 'invalid_body':
      return {
        kind: 'input',
        message: 'Sunucu isteği okuyamadı ya da istek çok büyük. Brief\'i kısaltıp yeniden gönderin.',
        resolution: 'none',
      };
    case 'brief_empty':
      return { kind: 'input', message: 'Brief boş olamaz.', resolution: 'none' };
    case 'brief_too_long':
      return {
        kind: 'input',
        message: 'Brief en fazla 2000 karakter olabilir.',
        resolution: 'none',
      };
    case 'brief_invalid':
      return {
        kind: 'input',
        message: 'Brief kabul edilmeyen karakterler içeriyor.',
        resolution: 'none',
      };
    case 'recipient_overflow':
      return {
        kind: 'input',
        message: `Mesaj ${body.overflow_count} alıcıda kanal limitini aşıyor. İçeriği yeniden üretin.`,
        resolution: 'regenerate-content',
      };
    case 'audience_empty':
      return {
        kind: 'input',
        message: 'İki kanalda da uygun alıcı yok. Brief\'i değiştirip kitleyi yeniden önerin.',
        resolution: 'edit-brief',
      };
    case 'brief_needs_criteria':
      return {
        kind: 'criteria',
        message:
          body.reason === 'everyone'
            ? 'Brief herkesi hedefliyor. Kitleyi daraltan en az bir kriter ekleyin.'
            : 'Brief kitle için fazla belirsiz. Desteklenen, somut bir kriter ekleyin.',
        resolution: 'edit-brief',
      };
    case 'segment_invalid':
      return {
        kind: 'model',
        message: 'Önerilen kitle kuralı doğrulamadan geçmedi.',
        resolution: 'retry',
      };
    case 'content_invalid':
      return {
        kind: 'model',
        message: 'Üretilen içerik doğrulamadan geçmedi.',
        resolution: 'retry',
      };
    case 'llm_refusal':
      return { kind: 'model', message: 'Model bu isteği yanıtlamadı.', resolution: 'retry' };
    case 'llm_max_tokens':
      return { kind: 'model', message: 'Modelin yanıtı yarım kaldı.', resolution: 'retry' };
    case 'llm_unavailable':
      return { kind: 'model', message: 'Modelden yanıt alınamadı.', resolution: 'retry' };
    case 'timeout':
      return {
        kind: 'model',
        title: 'İşlem zaman aşımına uğradı, tekrar deneyin',
        message: 'Yanıt ayrılan sürede hazırlanamadı.',
        resolution: 'retry',
      };
    case 'campaign_status_conflict':
      return {
        kind: 'conflict',
        message: 'Kampanya bu işlem için uygun durumda değil.',
        resolution: 'none',
      };
    case 'campaign_not_found':
      return {
        kind: 'conflict',
        title: 'Kampanya bulunamadı',
        message: 'Bu kampanya sunucuda yok.',
        resolution: 'new-campaign',
      };
    case 'internal_error':
      return {
        kind: 'model',
        title: SERVER_TITLE,
        message: 'Sunucuda beklenmeyen bir hata oluştu.',
        resolution: 'retry',
      };
    default:
      return unexpectedResponse();
  }
}

function unexpectedResponse(): FailureText {
  return {
    kind: 'model',
    title: SERVER_TITLE,
    message: 'Sunucudan zamanında ya da beklenen biçimde yanıt gelmedi.',
    resolution: 'retry',
  };
}

function describeTransport(reason: TransportError['reason']): FailureText {
  switch (reason) {
    case 'timeout':
      return {
        kind: 'model',
        title: SERVER_TITLE,
        message: 'İstek 90 saniyede yanıtlanmadı.',
        resolution: 'retry',
      };
    case 'network':
      return {
        kind: 'model',
        title: SERVER_TITLE,
        message: 'Sunucuya bağlanılamadı.',
        resolution: 'retry',
      };
    case 'unexpected_response':
      return unexpectedResponse();
  }
}

function buildFailure(
  text: FailureText,
  code: string,
  isOutcomeUnknown: boolean,
  details: Partial<Pick<Failure, 'issues' | 'unsupportedCriteria'>> = {}
): Failure {
  return {
    kind: text.kind,
    code,
    title: text.title ?? KIND_TITLES[text.kind],
    message: text.message,
    resolution: text.resolution,
    issues: details.issues ?? [],
    unsupportedCriteria: details.unsupportedCriteria ?? [],
    isOutcomeUnknown,
  };
}

export function describeFailure(error: unknown): Failure {
  if (error instanceof ApiError) {
    const { body } = error;
    return buildFailure(describeBody(body), body.error, error.status >= 500, {
      issues: 'errors' in body ? body.errors : [],
      unsupportedCriteria: 'unsupported_criteria' in body ? body.unsupported_criteria : [],
    });
  }
  if (error instanceof TransportError) {
    return buildFailure(describeTransport(error.reason), error.reason, true);
  }
  throw error;
}
