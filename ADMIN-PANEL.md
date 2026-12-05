# Admin Panel (18 options)

Send `/admin` to the bot (only `OWNER_ID` can open it).

| # | Option | What it does |
|---|--------|--------------|
| 1 | Statistics | Users, joined today / 7 days, referrals, balances, withdrawals, banned |
| 2 | User Details | Send a user ID -> full profile + Add / Remove / Ban buttons |
| 3 | Add Balance | `user_id amount` -> adds money, user gets a message |
| 4 | Remove Balance | `user_id amount` -> deducts money, user gets a message |
| 5 | Pending Withdrawals | Each request with **Paid** / **Reject (refund)** buttons |
| 6 | Withdrawal History | Last 10 paid / rejected requests |
| 7 | Channels | Add by **selecting the channel directly** (button), or remove |
| 8 | Broadcast | Send any message to all users, with a confirm step |
| 9 | Top Referrers | Top 10 users by referrals |
| 10 | Top Balances | Top 10 users by wallet balance |
| 11 | Recent Users | Last 10 users who joined |
| 12 | Ban User | Banned users cannot use the bot |
| 13 | Banned / Unban | List of banned users with Unban buttons |
| 14 | Referral Reward | Change reward per referral (saved, no restart needed) |
| 15 | Joining Bonus | Change the bonus new users get |
| 16 | Min Withdraw | Change the minimum withdrawal |
| 17 | Maintenance ON/OFF | Users see a maintenance message, owner still works |
| 18 | Withdrawals ON/OFF | Close / open withdrawals for everyone |

Notes
- Values set in the panel (14-18) are saved in MongoDB and override `.env`.
- Every withdrawal is now saved in the database (`withdrawals` collection), and a
  request can only be paid or refunded **once**, even if a button is pressed twice.
- Old withdrawal messages sent before this update still work with their old buttons.
- Use `/cancel` to stop any action the panel is waiting for.
