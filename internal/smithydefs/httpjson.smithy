$version: "2.0"
namespace gosmithy.protocols

/// A generic HTTP+JSON protocol. Values are encoded as JSON bodies, with
/// Smithy HTTP traits selecting labels, query parameters, headers, payloads,
/// and response codes.
@protocolDefinition(
    traits: [
        http
        httpError
        httpHeader
        httpLabel
        httpPayload
        httpPrefixHeaders
        httpQuery
        httpQueryParams
        httpResponseCode
        jsonName
        mediaType
        relaxedInput
        timestampFormat
    ]
)
@trait(selector: "service")
structure httpJson {}

/// Relaxes JSON input decoding for a service or a member. When enabled, a
/// Boolean or numeric member also accepts a quoted string, and a bigDecimal
/// member also accepts a quoted decimal string.
///
/// The trait may be applied to a service (the default for that service's
/// operation inputs) or to a scalar member (an override). A member trait wins
/// over the service trait.
@trait(selector: "service, member")
structure relaxedInput {
    /// Whether relaxed decoding is enabled. Defaults to true when the trait
    /// is applied.
    enabled: Boolean = true
}
