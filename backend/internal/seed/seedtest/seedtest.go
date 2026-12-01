// Package seedtest holds hand-written reference audience queries over the
// seeded data. Compiled segment rules are compared against them (D2), and the
// eval fixtures are built from them (D3).
//
// Every query returns (user id, SMS eligible, email eligible) rows.
package seedtest

// SampleBriefAudienceSQL is the case's sample brief: users in İstanbul who
// added to cart in the last 30 days and made no purchase after that add
// (DECISIONS #4).
const SampleBriefAudienceSQL = `
SELECT u.id, u.sms_opt_in AND u.phone IS NOT NULL, u.email_opt_in AND u.email IS NOT NULL
FROM users u
WHERE u.city = 'İstanbul'
  AND EXISTS (
    SELECT 1
    FROM user_events cart
    WHERE cart.user_id = u.id
      AND cart.type = 'add_to_cart'
      AND cart.occurred_at >= now() - interval '30 days'
      AND NOT EXISTS (
        SELECT 1
        FROM user_events purchase
        WHERE purchase.user_id = u.id
          AND purchase.type = 'purchase'
          AND purchase.occurred_at > cart.occurred_at
      )
  )`

// RecentBuyersInAnkaraOrIzmirSQL: users in Ankara or İzmir who purchased in
// the last 14 days.
const RecentBuyersInAnkaraOrIzmirSQL = `
SELECT u.id, u.sms_opt_in AND u.phone IS NOT NULL, u.email_opt_in AND u.email IS NOT NULL
FROM users u
WHERE u.city IN ('Ankara', 'İzmir')
  AND EXISTS (
    SELECT 1
    FROM user_events purchase
    WHERE purchase.user_id = u.id
      AND purchase.type = 'purchase'
      AND purchase.occurred_at >= now() - interval '14 days'
  )`

// BursaOrRecentCartOutsideIstanbulSQL: users in Bursa, or users outside
// İstanbul who added to cart in the last 7 days.
const BursaOrRecentCartOutsideIstanbulSQL = `
SELECT u.id, u.sms_opt_in AND u.phone IS NOT NULL, u.email_opt_in AND u.email IS NOT NULL
FROM users u
WHERE u.city = 'Bursa'
   OR (
     u.city <> 'İstanbul'
     AND EXISTS (
       SELECT 1
       FROM user_events cart
       WHERE cart.user_id = u.id
         AND cart.type = 'add_to_cart'
         AND cart.occurred_at >= now() - interval '7 days'
     )
   )`

// LapsedOutsideBigCitiesSQL: users outside İstanbul and Ankara with no
// purchase in the last 90 days.
const LapsedOutsideBigCitiesSQL = `
SELECT u.id, u.sms_opt_in AND u.phone IS NOT NULL, u.email_opt_in AND u.email IS NOT NULL
FROM users u
WHERE u.city NOT IN ('İstanbul', 'Ankara')
  AND NOT EXISTS (
    SELECT 1
    FROM user_events purchase
    WHERE purchase.user_id = u.id
      AND purchase.type = 'purchase'
      AND purchase.occurred_at >= now() - interval '90 days'
  )`
